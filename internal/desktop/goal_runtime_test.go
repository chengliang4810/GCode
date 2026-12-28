package desktop

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func TestGoalRealCoreBudgetEditAndResume(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			var calls atomic.Int32
			app := projectApp(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if calls.Add(1) > 9 {
					http.Error(w, "unexpected continuation", http.StatusBadRequest)
					return
				}
				text := string(body)
				switch {
				case strings.Contains(text, "Recheck the final package") && !strings.Contains(text, "verified-again"):
					fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"verified-again","function":{"name":"update_goal","arguments":"{\"status\":\"complete\"}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n")
				case strings.Contains(text, "approved-goal"):
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Finished the approved goal.\"},\"finish_reason\":\"stop\"}]}\n\n")
				case strings.Contains(text, "Verify the edited goal"):
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"approved-goal\",\"function\":{\"name\":\"update_goal\",\"arguments\":\"{\\\"status\\\":\\\"complete\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n")
				default:
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Review ready.\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":20,\"completion_tokens\":4,\"total_tokens\":24}}\n\n")
				}
				fmt.Fprint(w, "data: [DONE]\n\n")
			})
			id := app.state.Sessions[0].ID
			theme, width := "light", float32(900)
			if dark {
				theme, width = "dark", 1320
			}
			settings := app.state.Settings
			settings.Appearance.Mode = theme
			if err := app.service.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &settings}); err != nil {
				t.Fatal(err)
			}
			app.apply(desktopSnapshot(t, app.service, id))
			app.selectSession(id)
			app.palette = design.Palette("gcode-"+theme, dark)
			tt := ui.NewTester(app.View, width, 740)
			defer tt.Close()
			click := func(name string) {
				t.Helper()
				if err := tt.Click(name); err != nil {
					t.Fatalf("%v screen=%v, toast=%+v", err, tt.Texts(), app.latestToast().message)
				}
				tt.Frame()
			}
			typeIn := func(name, text string) {
				t.Helper()
				field, ok := tt.AccessByRole(ui.RoleTextField, name)
				if !ok || field.Bounds.H <= 0 {
					t.Fatalf("field %s not shown: %+v", name, field)
				}
				tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type(text)
				tt.Frame()
			}
			wait := func(status contracts.GoalStatus) *contracts.SessionGoal {
				t.Helper()
				state := awaitDesktopSnapshot(t, app.service, id, func(s contracts.Snapshot) bool {
					for _, session := range s.Sessions {
						if session.ID == id {
							return session.Status == contracts.Idle && session.Goal != nil && session.Goal.Status == status
						}
					}
					return false
				})
				app.apply(state)
				tt.Frame()
				return app.currentSession().Goal
			}
			if !app.send("/goal", "") {
				t.Fatal("goal command rejected")
			}
			tt.Frame()
			typeIn("Goal objective", "Verify the current build")
			typeIn("Token budget (optional)", "-1")
			click("Create goal")
			if !tt.HasText("Enter a positive token budget") || calls.Load() != 0 {
				t.Fatalf("invalid budget: %v", tt.Texts())
			}
			typeIn("Token budget (optional)", "10")
			click("Create goal")
			limited := wait(contracts.GoalBudgetLimited)
			if limited.TokenBudget == nil || *limited.TokenBudget != 10 || limited.TokensUsed < 24 || !tt.HasText("Token budget reached") {
				t.Fatalf("limited: %+v, %v", limited, tt.Texts())
			}
			previous := calls.Load()
			click("Edit goal")
			typeIn("Goal objective", "Review on hold")
			click("Close dialog")
			click("Edit goal")
			if app.goalEditor(id).draft != "Review on hold" {
				t.Fatal("lost form changes on close")
			}
			click("Reload goal")
			if app.goalEditor(id).draft != limited.Objective {
				t.Fatal("reload did not restore saved objective")
			}
			typeIn("Token budget (optional)", "12")
			click("Save goal")
			stillLimited := app.currentSession().Goal
			if stillLimited == nil || stillLimited.Status != contracts.GoalBudgetLimited || stillLimited.TokenBudget == nil || *stillLimited.TokenBudget != 12 || calls.Load() != previous {
				t.Fatalf("insufficient budget incorrectly resumed: %+v", stillLimited)
			}
			click("Edit goal")
			typeIn("Goal objective", "Verify the edited goal")
			typeIn("Token budget (optional)", "5000")
			tt.Advance(300 * time.Millisecond)
			captureFrostEvidence(t, tt, fmt.Sprintf("goal-desktop-editor-%t", dark))
			click("Save and resume")
			complete := wait(contracts.GoalComplete)
			if complete.ID != limited.ID || !tt.HasText("Completed goal") || complete.TokenBudget == nil || *complete.TokenBudget != 5000 || complete.Objective != "Verify the edited goal" || calls.Load() <= previous {
				t.Fatalf("completed: %+v", complete)
			}
			previous = calls.Load()
			click("Edit goal")
			typeIn("Goal objective", "Recheck the final package")
			click("Save and resume")
			again := wait(contracts.GoalComplete)
			if again.ID != complete.ID || again.Objective != "Recheck the final package" || again.Revision <= complete.Revision || calls.Load() <= previous {
				t.Fatalf("completed goal did not run again: %+v", again)
			}
			click("Clear goal")
			if app.currentSession().Goal != nil || tt.HasText("Completed goal") {
				t.Fatal("clear failed")
			}
		})
	}
}

func TestGoalRealCoreComposerCreationPauseResumeAndStop(t *testing.T) {
	entered := make(chan struct{}, 4)
	shutdown := make(chan struct{})
	defer close(shutdown)
	app := projectApp(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		entered <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-shutdown:
		}
	})
	id := app.state.Sessions[0].ID
	app.selectSession(id)
	tt := ui.NewTester(app.View, 1320, 880)
	defer tt.Close()
	if err := tt.Focus("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("/goal Check the project")
	tt.Key(0, ui.KeyEnter)
	waitForRun := func() {
		t.Helper()
		select {
		case <-entered:
		case <-time.After(8 * time.Second):
			t.Fatalf("goal not started: %v %s", tt.Texts(), app.errorText)
		}
		app.apply(desktopSnapshot(t, app.service, id))
		tt.Frame()
	}
	pause := func() {
		t.Helper()
		if err := tt.Click("Pause goal"); err != nil {
			t.Fatal(err)
		}
		state := awaitDesktopSnapshot(t, app.service, id, func(s contracts.Snapshot) bool {
			for _, session := range s.Sessions {
				if session.ID == id {
					return session.Status == contracts.Idle && session.Goal != nil && session.Goal.Status == contracts.GoalPaused
				}
			}
			return false
		})
		app.apply(state)
		tt.Frame()
	}
	waitForRun()
	start := app.currentSession().Goal
	if start == nil || start.TokenBudget != nil || start.Objective != "Check the project" {
		t.Fatalf("slash goal: %+v", start)
	}
	pause()
	if err := tt.Click("Resume goal"); err != nil {
		t.Fatal(err)
	}
	waitForRun()
	if current := app.currentSession().Goal; current == nil || current.ID != start.ID || current.Status != contracts.GoalActive {
		t.Fatalf("resumed: %+v", current)
	}
	pause()
	if err := tt.Click("Clear goal"); err != nil {
		t.Fatal(err)
	}
	if current := app.currentSession().Goal; current != nil {
		t.Fatalf("not cleared: %+v", current)
	}
}
