package desktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	"github.com/egoist/mygo/ui"
)

func TestGoalHeaderDurationPreservesWholeSeconds(t *testing.T) {
	a := testApp(t)
	for _, test := range []struct {
		seconds int64
		want    string
	}{{0, "0s"}, {59, "59s"}, {60, "1m"}, {3599, "59m 59s"}, {3600, "1h"}, {3634, "1h 34s"}, {86399, "23h 59m 59s"}, {86400, "1d"}} {
		t.Run(test.want, func(t *testing.T) {
			session := contracts.Session{ID: "duration", Goal: &contracts.SessionGoal{ID: "goal", Objective: "Confirm the current build", Status: contracts.GoalPaused, TimeUsedMS: test.seconds*1000 + 999}}
			tt := ui.NewTester(func() {
				ui.Current().SetTheme(a.palette.UI())
				a.drawGoalBanner(session.ID, func() contracts.Session { return session })
			}, 900, 200)
			defer tt.Close()
			if !tt.HasText(test.want) {
				t.Fatalf("duration %s: %v", test.want, tt.Texts())
			}
		})
	}
	now := time.Now()
	start := now.Add(-1850 * time.Millisecond)
	goal := &contracts.SessionGoal{Status: contracts.GoalActive, TimeUsedMS: 200, ActiveSince: &start}
	if elapsed := goalElapsed(goal, now); elapsed != 2050 {
		t.Fatalf("active elapsed %d", elapsed)
	}
	goal.Status = contracts.GoalPaused
	if elapsed := goalElapsed(goal, now); elapsed != 200 {
		t.Fatalf("paused elapsed %d", elapsed)
	}
}

func TestGoalStatusBannerActionsAtNarrowWidth(t *testing.T) {
	a := testApp(t)
	for _, tc := range []struct {
		status        contracts.GoalStatus
		label, action string
	}{{contracts.GoalActive, "Active goal", "Pause goal"}, {contracts.GoalPaused, "Paused goal", "Resume goal"}, {contracts.GoalComplete, "Completed goal", ""}, {contracts.GoalBlocked, "Blocked goal", "Resume goal"}, {contracts.GoalBudgetLimited, "Token budget reached", ""}, {contracts.GoalUsageLimited, "Usage limit reached", "Resume goal"}} {
		t.Run(string(tc.status), func(t *testing.T) {
			budget := int64(50_000)
			goal := &contracts.SessionGoal{ID: "g", Objective: "Verify the build and review all output files", Status: tc.status, TokensUsed: 12_500, TokenBudget: &budget, UnknownUsageCount: 1}
			if tc.status == contracts.GoalBudgetLimited {
				goal.TokensUsed = 56000
			}
			session := contracts.Session{ID: "s", Goal: goal}
			tt := ui.NewTesterWith(func() {
				ui.Current().SetTheme(design.Palette("gcode-dark", true).UI())
				a.drawGoalBanner(session.ID, func() contracts.Session { return session })
			}, 360, 180, ui.TesterOptions{Preferences: ui.Preferences{TextScale: 1.3}})
			defer tt.Close()
			if !tt.HasText(tc.label) || !tt.HasText(i18n.CompactTokens(goal.TokensUsed)+" / "+i18n.CompactTokens(budget)) {
				t.Fatalf("status missing: %v", tt.Texts())
			}
			for _, name := range []string{"Edit goal", "Clear goal", "Pause goal", "Resume goal"} {
				node, found := tt.AccessByRole(ui.RoleButton, name)
				want := name == "Edit goal" || name == "Clear goal" || tc.action == name
				if found != want || found && (node.Bounds.X < 0 || node.Bounds.X+node.Bounds.W > 360.5) {
					t.Fatalf("control %s: %+v, found=%v", name, node, found)
				}
			}
			if text := a.goalUsageText(goal); !strings.Contains(text, "Usage incomplete.") || !strings.Contains(text, "50,000") {
				t.Fatalf("unknown usage: %s", text)
			}
			captureFrostEvidence(t, tt, fmt.Sprintf("goal-banner-%s", tc.status))
		})
	}
}

func TestGoalRequiresModelOnlyForExecution(t *testing.T) {
	a := testApp(t)
	id := a.state.Sessions[0].ID
	a.selectSession(id)
	models := a.state.Models
	a.state.Models = nil
	tt := ui.NewTester(a.View, 1320, 860)
	defer tt.Close()
	check := func(label string, disabled bool) {
		t.Helper()
		node, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok || node.Disabled != disabled {
			t.Fatalf("%s found=%v disabled=%v, want disabled=%v", label, ok, node.Disabled, disabled)
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Start a goal"); ok {
		t.Fatal("unexpected goal shortcut")
	}
	session := &a.state.Sessions[a.state.SessionIndex(id)]
	session.Goal = &contracts.SessionGoal{ID: "g", Objective: "Build", Status: contracts.GoalPaused}
	a.publishTranscriptUpdates()
	tt.Frame()
	check("Resume goal", true)
	check("Clear goal", false)
	check("Edit goal", false)
	editor := a.goalEditor(id)
	editor.load(session.Goal)
	editor.draft = "Build again"
	a.openGoalEditor(id)
	tt.Frame()
	check("Save goal", false)
	session.Goal.Status = contracts.GoalBudgetLimited
	a.publishTranscriptUpdates()
	tt.Frame()
	check("Save and resume", true)
	a.saveGoalEditor(id, editor)
	if a.goalActions[id] || editor.draft != "Build again" {
		t.Fatal("shortcut submitted or cleared a draft without a model")
	}
	a.state.Models = models
	a.publishTranscriptUpdates()
	tt.Frame()
	check("Save and resume", false)
}
