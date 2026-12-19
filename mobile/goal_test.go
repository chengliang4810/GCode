package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/model"
	"github.com/egoist/mygo/ui"
)

func TestMobileGoalControlsUseHostProjection(t *testing.T) {
	for _, shape := range []struct {
		width, height float32
		dark          bool
	}{
		{320, 720, false}, {800, 440, true},
	} {
		t.Run(fmt.Sprint(shape.dark), func(t *testing.T) {
			a := newApp()
			a.language = i18n.English
			a.screen = screenTranscript
			core, source := mountConversationCreationHost(t, a)
			started := make(chan struct{}, 2)
			closing := make(chan struct{})
			var released, planned atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				if !released.Load() {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Initial review."},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":4,"total_tokens":24}}`+"\n\ndata: [DONE]\n\n")
					return
				}
				if !planned.Swap(true) {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"mobile-goal-progress","function":{"name":"update_plan","arguments":"{\"plan\":[{\"step\":\"Check output\",\"status\":\"in_progress\"}]}"}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n")
					return
				}
				select {
				case started <- struct{}{}:
				case <-closing:
					return
				}
				select {
				case <-r.Context().Done():
				case <-closing:
				}
			}))
			defer server.Close()
			defer close(closing)
			ctx := t.Context()
			state, err := core.Snapshot(ctx)
			if err != nil {
				t.Fatal(err)
			}
			state.Settings.General.ThreadNamingModel = "first-message"
			if err := core.Execute(ctx, contracts.Command{Kind: "settings.update", Settings: &state.Settings}); err != nil {
				t.Fatal(err)
			}
			provider := model.Provider{ID: "phone", Name: "Local", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "goal"}}}
			if err := core.Execute(ctx, contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: provider}}); err != nil {
				t.Fatal(err)
			}
			modelID := "phone/goal"
			if err := core.Execute(ctx, contracts.Command{Kind: "session.update", SessionID: source.ID, Session: &contracts.SessionUpdate{ID: source.ID, ModelID: &modelID}}); err != nil {
				t.Fatal(err)
			}
			eventually(t, 5*time.Second, "phone model selection", func() bool {
				session, ok := a.link.session(source.ID)
				return ok && session.ModelID == modelID
			})
			tt := ui.NewTesterWith(a.view, shape.width, shape.height, ui.TesterOptions{Dark: shape.dark})
			defer tt.Close()
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatalf("%v, screen=%v, error=%s", err, tt.Texts(), a.mobileGoal().failure.Peek())
				}
				tt.Frame()
			}
			input := func(label, text string) {
				t.Helper()
				field, ok := tt.AccessByRole(ui.RoleTextField, label)
				if !ok || field.Bounds.H <= 0 {
					t.Fatalf("field %s not shown: %+v, screen=%v", label, field, tt.Texts())
				}
				tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type(text)
				tt.Frame()
			}
			wait := func(status contracts.GoalStatus, expected string) *contracts.SessionGoal {
				t.Helper()
				if failure := a.mobileGoal().failure.Peek(); failure != "" {
					t.Fatal(failure)
				}
				if status == contracts.GoalActive {
					select {
					case <-started:
					case <-time.After(6 * time.Second):
						t.Fatalf("request missing, screen=%v", tt.Texts())
					}
				}
				var goal *contracts.SessionGoal
				eventually(t, 8*time.Second, "goal state "+string(status), func() bool {
					session, ok := a.link.session(source.ID)
					if !ok {
						return false
					}
					goal = session.Goal
					if status == "" {
						return goal == nil
					}
					return goal != nil && goal.Status == status && goal.Objective == expected && (status == contracts.GoalActive || session.Status == contracts.Idle)
				})
				a.hostProjectionChanged()
				tt.Frame()
				return goal
			}
			click("Start a goal")
			input("Goal objective", "Check the project")
			input("Token budget (optional)", "0")
			click("Create goal")
			if !tt.HasText("Enter a positive token budget") {
				t.Fatalf("invalid budget accepted: %v", tt.Texts())
			}
			input("Token budget (optional)", "10")
			click("Create goal")
			limited := wait(contracts.GoalBudgetLimited, "Check the project")
			if limited.TokenBudget == nil || *limited.TokenBudget != 10 || limited.TokensUsed < 24 {
				t.Fatalf("budget not enforced: %+v", limited)
			}
			click("Edit goal")
			input("Token budget (optional)", "3000")
			released.Store(true)
			click("Save and resume")
			initial := wait(contracts.GoalActive, "Check the project")
			eventually(t, 5*time.Second, "host checklist arrives in the conversation", func() bool {
				_, status, _ := a.link.transcriptViewState(source.ID, false, a.language)
				return status.Todo.Label != ""
			})
			a.hostProjectionChanged()
			tt.Frame()
			if !tt.HasText("Check output") {
				t.Fatalf("live checklist missing: %v", tt.Texts())
			}
			if initial.TokenBudget == nil || *initial.TokenBudget != 3000 || initial.ID != limited.ID || !tt.HasText(i18n.CompactTokens(initial.TokensUsed)+" / "+i18n.CompactTokens(3000)) {
				t.Fatalf("goal budget missing: %+v, %v", initial, tt.Texts())
			}
			click("Edit goal")
			click("Pause goal")
			wait(contracts.GoalPaused, "Check the project")
			click("Edit goal")
			input("Goal objective", "Check the build")
			input("Token budget (optional)", "6000")
			a.hostProjectionChanged()
			tt.Frame()
			if a.mobileGoal().draft.Peek() != "Check the build" {
				t.Fatal("host projection replaced unsaved draft")
			}
			writeConversationActionShot(t, tt, fmt.Sprintf("goal-mobile-edit-%t", shape.dark))
			click("Save goal")
			paused := wait(contracts.GoalPaused, "Check the build")
			if paused.ID != initial.ID || paused.TokenBudget == nil || *paused.TokenBudget != 6000 {
				t.Fatalf("edited goal: %+v", paused)
			}
			click("Edit goal")
			click("Resume goal")
			wait(contracts.GoalActive, "Check the build")
			click("Edit goal")
			click("Clear goal")
			wait("", "")
			final, err := core.Snapshot(ctx, source.ID)
			if err != nil || final.Sessions[0].Goal != nil {
				t.Fatalf("goal on host: %+v, %v", final.Sessions, err)
			}
		})
	}
}

func TestMobileGoalDetailsAtLargerTextScale(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	budget := int64(1200)
	goal := &contracts.SessionGoal{ID: "s", Objective: "Review the project", Status: contracts.GoalBudgetLimited, TokensUsed: 1234, TokenBudget: &budget, Reason: "Review paused until the budget changes."}
	tt := ui.NewTesterWith(func() {
		a.composerProgress(a.phoneTokens(), conversationStatus{Goal: goal})
	}, 320, 700, ui.TesterOptions{Preferences: ui.Preferences{TextScale: 1.5}})
	defer tt.Close()
	if err := tt.Click("Token budget reached: Review the project"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	for _, text := range []string{"Token budget reached", "1234 / 1200", goal.Reason} {
		if !tt.HasText(text) {
			t.Fatalf("missing %q: %v", text, tt.Texts())
		}
	}
}
