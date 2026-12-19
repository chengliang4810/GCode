package desktop

import (
	"fmt"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/model"
	"github.com/egoist/mygo/ui"
)

func TestAutomationVisualScheduleRoundTrip(t *testing.T) {
	now := time.Date(2026, time.December, 19, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		kind, source, generated string
		once                    bool
	}{
		{"daily", "15 23 * * *", "15 23 * * *", false},
		{"weekly", "0 9 * * 1-5", "0 9 * * 1,2,3,4,5", false},
		{"weekly", "5 0 * * 0,6", "5 0 * * 0,6", false},
		{"monthly", "20 17 31 * *", "20 17 31 * *", false},
		{"date", "0 9 29 2 *", "0 9 29 2 *", true},
		{"fixed", "*/15 * * * *", "*/15 * * * *", false},
		{"fixed", "0 */6 * * *", "0 */6 * * *", false},
		{"cron", "*/17 0-12 * * 1,4", "*/17 0-12 * * 1,4", false},
		{"cron", "0 10 1 3 *", "0 10 1 3 *", false},
	} {
		d := contracts.Automation{Mode: "cron", Cron: tc.source, Timezone: "UTC", Once: tc.once}
		s := readAutomationSchedule(d, now)
		if s.kind != tc.kind {
			t.Fatalf("parsed %q as %s", tc.source, s.kind)
		}
		if msg := s.apply(&d, ""); msg != "" || d.Cron != tc.generated || d.Mode != "cron" || d.Once != tc.once {
			t.Fatalf("%s generated %q, %s", tc.source, d.Cron, msg)
		}
		if tc.kind == "date" {
			at, ok := s.nextDate(now, "UTC")
			if !ok || at.Year() != 2028 || at.Day() != 29 || at.Month() != time.February {
				t.Fatalf("leap: %v", at)
			}
			s.day = "30"
			if msg := s.apply(&d, ""); msg == "" {
				t.Fatal("accepted a nonexistent date")
			}
		}
	}
	var d contracts.Automation
	if (automationSchedule{kind: "weekly"}).apply(&d, "") == "" {
		t.Fatal("saved an empty weekly schedule")
	}
	if (automationSchedule{kind: "interval"}).apply(&d, "59") == "" {
		t.Fatal("saved invalid completion interval")
	}
	if (automationSchedule{kind: "interval"}).apply(&d, "7200") != "" || d.IntervalSeconds != 7200 {
		t.Fatal("discarded completion interval")
	}
}

func TestAutomationVisualScheduleEditor(t *testing.T) {
	for _, dark := range []bool{false, true} {
		width := float32(620)
		if dark {
			width = 1080
		}
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			app, core := settingsTestApp(t)
			if err := core.Execute(t.Context(), contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{ID: "auto", Name: "Local", Protocol: model.Chat, BaseURL: "http://127.0.0.1:1", Models: []model.Model{{ID: "model"}}}}}); err != nil {
				t.Fatal(err)
			}
			if err := core.Execute(t.Context(), contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Name: "Workspace", Path: t.TempDir()}}); err != nil {
				t.Fatal(err)
			}
			state, err := core.Snapshot(t.Context())
			if err != nil || len(state.Projects) == 0 {
				t.Fatalf("projects: %v", err)
			}
			app.apply(state)
			theme := "gcode-light"
			if dark {
				theme = "gcode-dark"
			}
			app.palette = design.Palette(theme, dark)
			app.editAutomation(nil)
			d := &app.automationUI.Draft
			d.Name, d.Prompt, d.ProjectID = "Review", "Review changes", state.Projects[0].ID
			tt := ui.NewTester(func() { ui.Current().SetTheme(app.palette.UI()); app.automationPage() }, width, 1200)
			click := func(key string) {
				t.Helper()
				if err := tt.Click(key); err != nil {
					t.Fatalf("%v; controls=%v", err, tt.Texts())
				}
				tt.Frame()
			}
			click("Mon")
			click("Sat")
			if !tt.HasText("0 9 * * 2,3,4,5,6") {
				t.Fatalf("weekly preview: %v", tt.Texts())
			}
			captureFrostEvidence(t, tt, fmt.Sprintf("automation-visual-weekly-%t", dark))
			click("Schedule")
			click("Daily")
			if !tt.HasText("0 9 * * *") || tt.HasText("Mon") {
				t.Fatalf("daily preview: %v", tt.Texts())
			}
			click("Hour")
			click("03")
			if !tt.HasText("0 3 * * *") {
				t.Fatalf("hour selection: %v", tt.Texts())
			}
			click("Minute")
			tt.Key(0, ui.KeyEnd)
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if !tt.HasText("59 3 * * *") {
				t.Fatalf("minute selection: %v", tt.Texts())
			}
			click("Schedule")
			click("Custom Cron")
			var actual string
			for _, node := range tt.Access().Nodes {
				if node.Label == "Cron expression (five fields)" {
					actual = node.Value
				}
			}
			if actual != "59 3 * * *" {
				t.Fatalf("custom expression: editor=%q draft=%q", actual, d.Cron)
			}
			click("Schedule")
			click("Specific date")
			if !tt.HasText("Next run") || tt.HasText("Run once") {
				t.Fatalf("specific date: %v", tt.Texts())
			}
			click("Schedule")
			click("Fixed interval")
			if !tt.HasText("Every") || !tt.HasText(app.automationUI.schedule.step) {
				t.Fatalf("fixed schedule: %v", tt.Texts())
			}
			click("Schedule")
			click("Monthly")
			click("Enabled")
			click("Save")
			state, err = core.Snapshot(t.Context())
			if err != nil || len(state.Automations) != 1 {
				t.Fatalf("schedule missing: %v, %s", err, app.automationUI.Error)
			}
			saved := state.Automations[0]
			if saved.Enabled || saved.ProjectID != d.ProjectID || saved.Cron != app.automationUI.schedule.expression() {
				t.Fatalf("saved %+v", saved)
			}
			app.editAutomation(&saved)
			tt.Frame()
			if !tt.HasText("Monthly") || !tt.HasText("03") {
				t.Fatalf("lost schedule on reopen: %v", tt.Texts())
			}
		})
	}
}
