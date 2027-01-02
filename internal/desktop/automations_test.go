package desktop

import (
	"context"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/model"
	"gcode/internal/remote"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestAutomationRemoteCreationSurvivesSnapshotFailure(t *testing.T) {
	for _, early := range []bool{false, true} {
		t.Run(fmt.Sprintf("subscriptionFirst=%t", early), func(t *testing.T) {
			app, core := settingsTestApp(t)
			devices, err := remote.OpenDevices(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			code, _, err := devices.BootstrapCode()
			if err != nil {
				t.Fatal(err)
			}
			_, token, err := devices.Pair(code, "automation editor")
			if err != nil {
				t.Fatal(err)
			}
			handler, err := (remote.Server{Core: core, Devices: devices}).Handler()
			if err != nil {
				t.Fatal(err)
			}
			var failRead atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/snapshot" && failRead.Swap(false) {
					http.Error(w, "read unavailable", http.StatusServiceUnavailable)
					return
				}
				handler.ServeHTTP(w, r)
			}))
			defer server.Close()
			client, err := remote.NewClient(server.URL, token)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			app.service = client
			defer func() { app.service = core }()
			app.editAutomation(nil)
			state := &app.automationUI
			state.Draft.Name, state.Draft.Enabled = "Review", false
			id := state.Draft.ID
			tt := ui.NewTester(func() { ui.Current().SetTheme(app.palette.UI()); app.automationPage(func() float32 { return 900 }) }, 900, 900)
			save := func() {
				t.Helper()
				if err := tt.Click("Save"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			save()
			if !state.Open || state.Error == "" || state.Draft.Name != "Review" || len(desktopSnapshot(t, core).Automations) != 0 {
				t.Fatal("a rejected write did not retain the original draft")
			}
			state.Draft.Prompt = "Review the project"
			if early {
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				events, err := core.Subscribe(ctx)
				if err != nil {
					t.Fatal(err)
				}
				// The subscription delivers a committed attempt before the editor receives a result.
				desktopExecute(t, client, contracts.EditAutomation{Action: contracts.SaveAutomation, Create: true, Automation: &state.Draft})
				for len(app.state.Automations) == 0 {
					select {
					case event, ok := <-events:
						if !ok {
							t.Fatal("subscription closed before creation")
						}
						app.applyEvent(event)
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					}
				}
				tt.Frame()
			}
			failRead.Store(true)
			save()
			if failRead.Load() || state.Open || state.Busy || state.Error != "" || state.visible.Peek() {
				t.Fatalf("accepted write remained retryable: open=%t error=%q", state.Open, state.Error)
			}
			recovered := desktopSnapshot(t, client)
			if len(recovered.Automations) != 1 || recovered.Automations[0].ID != id || id == "" || recovered.Automations[0].Enabled {
				t.Fatalf("recovered tasks: %+v", recovered.Automations)
			}
			app.apply(recovered)
			desktopExecute(t, client, contracts.EditAutomation{Action: contracts.SaveAutomation, Create: true, Automation: &state.Draft})
			if after := desktopSnapshot(t, core); len(after.Automations) != 1 || after.Automations[0].ID != id || after.Revision != recovered.Revision {
				t.Fatalf("a fresh transport ID repeated a creation: %+v", after.Automations)
			}
			app.editAutomation(nil)
			if state.Draft.ID == id || state.Draft.ID == "" {
				t.Fatal("distinct creation intents reused the same identity")
			}
		})
	}
}

func TestAutomationSettingsRealCoreCRUD(t *testing.T) {
	app, core := settingsTestApp(t)
	if err := core.SaveProvider(t.Context(), contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: model.Provider{ID: "schedule", Name: "Test", Protocol: model.Chat, BaseURL: "http://127.0.0.1:1", Models: []model.Model{{ID: "model"}}}}}); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := core.Snapshot(t.Context())
	app.apply(snapshot)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8)).Children(func() { app.automationPage(func() float32 { return 900 }) })
	}, 900, 1400)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if app.automationUI.Error != "" {
			t.Fatal(app.automationUI.Error)
		}
	}
	click("New automation")
	app.automationUI.Draft.Name = "Daily review"
	app.automationUI.Draft.Prompt = "Review changes"
	tt.Frame()
	click("Save")
	state, _ := core.Snapshot(context.Background())
	if len(state.Automations) != 1 || state.Automations[0].Name != "Daily review" {
		t.Fatalf("save failed: %+v", state.Automations)
	}
	click("Pause")
	state, _ = core.Snapshot(t.Context())
	if state.Automations[0].Enabled {
		t.Fatal("pause did not persist")
	}
	click("Edit")
	app.automationUI.Draft.Prompt = "Review and test"
	tt.Frame()
	click("Save")
	state, _ = core.Snapshot(t.Context())
	if state.Automations[0].Prompt != "Review and test" {
		t.Fatal("edit did not persist")
	}
	click("Delete")
	click("Confirm delete")
	state, _ = core.Snapshot(t.Context())
	if len(state.Automations) != 0 {
		t.Fatal("delete failed")
	}
}

func TestAutomationSettingsInvalidDraftAndRender(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{900, 1320} {
			t.Run(fmt.Sprintf("%t-%d", dark, width), func(t *testing.T) {
				app, _ := settingsTestApp(t)
				theme := "gcode-light"
				if dark {
					theme = "gcode-dark"
				}
				app.palette = design.Palette(theme, dark)
				app.editAutomation(nil)
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(app.palette.UI())
					app.automationPage(func() float32 { return float32(width) })
				}, float32(width), 1000)
				if err := tt.Click("Save"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if !app.automationUI.Open || app.automationUI.Error == "" {
					t.Fatal("invalid draft was discarded")
				}
				if dir := os.Getenv("GCODE_FEATURE_EVIDENCE"); dir != "" {
					tt.Advance(250 * time.Millisecond)
					if err := os.MkdirAll(dir, 0755); err != nil {
						t.Fatal(err)
					}
					f, err := os.Create(filepath.Join(dir, fmt.Sprintf("automations-%t-%d.png", dark, width)))
					if err != nil {
						t.Fatal(err)
					}
					err = png.Encode(f, tt.Image())
					closeErr := f.Close()
					if err != nil || closeErr != nil {
						t.Fatalf("render: %v %v", err, closeErr)
					}
				}
			})
		}
	}
}

func TestAutomationsSidebarEntryAndIndependentPage(t *testing.T) {
	for _, language := range []string{"en", "zh-CN"} {
		for _, dark := range []bool{false, true} {
			for _, width := range []int{900, 1320} {
				t.Run(fmt.Sprintf("%s-%t-%d", language, dark, width), func(t *testing.T) {
					app := testApp(t)
					firstID := app.state.Sessions[0].ID
					app.state.Settings.General.Language = language
					app.state.Settings.Appearance.Mode = "light"
					if dark {
						app.state.Settings.Appearance.Mode = "dark"
					}
					app.navigate("chat/" + firstID)
					app.draft = "保留原对话的草稿"
					tt := ui.NewTester(app.View, float32(width), 880)
					create, ok := tt.Find(app.t("New conversation"))
					if !ok {
						t.Fatal("new conversation entry missing")
					}
					entry, ok := tt.Find(app.t("Automations"))
					if !ok {
						t.Fatal("automation entry missing")
					}
					if entry.Y < create.Y+create.H || entry.X != create.X {
						t.Fatalf("automation must follow new conversation: create=%+v entry=%+v", create, entry)
					}
					for _, section := range app.sections() {
						if section == "Automations" {
							t.Fatal("automation still appears in settings")
						}
					}
					if err := tt.Click(app.t("Automations")); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					if app.route != "automations" || !tt.HasText(app.t("New automation")) {
						t.Fatalf("independent page missing: route=%s", app.route)
					}
					if app.sessionID != firstID || app.draft != "保留原对话的草稿" {
						t.Fatal("opening automations changed conversation or draft")
					}
					if tt.HasText(app.t("Toggle right pane")) {
						t.Fatal("conversation workspace controls leaked into automation page")
					}
					app.back(-1)
					tt.Frame()
					if app.route != "chat" || app.sessionID != firstID || app.draft != "保留原对话的草稿" {
						t.Fatal("back lost conversation draft")
					}
					app.back(1)
					tt.Frame()
					if app.route != "automations" {
						t.Fatal("forward failed to restore automation page")
					}
					if err := tt.Click(app.t("New conversation")); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					if app.route != "chat" || app.sessionID != "" {
						t.Fatal("new conversation did not leave automation page")
					}
				})
			}
		}
	}
}

func TestAutomationMasterDetailLayout(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{620, 1100} {
			t.Run(fmt.Sprintf("%t-%d", dark, width), func(t *testing.T) {
				app, _ := settingsTestApp(t)
				theme := "gcode-light"
				if dark {
					theme = "gcode-dark"
				}
				app.palette = design.Palette(theme, dark)
				now := time.Now()
				app.state.Automations = []contracts.Automation{
					{ID: "daily", Name: "Daily review", Prompt: "Review the project changes and identify follow-up work.", Cron: "0 9 * * 1-5", Timezone: "Asia/Shanghai", Enabled: true, NextAt: now.Add(time.Hour)},
					{ID: "weekly", Name: "Weekly summary", Prompt: "Summarize the week's work.", Cron: "0 10 * * 1", Timezone: "UTC", Enabled: false},
				}
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(app.palette.UI())
					app.automationPage(func() float32 { return float32(width) })
				}, float32(width), 780)
				if !tt.HasText("Working directory") || !tt.HasText("0 9 * * 1-5") {
					t.Fatalf("missing detail: %v", tt.Texts())
				}
				if width < 800 {
					list, ok := tt.Find("Daily review")
					if !ok {
						t.Fatal("missing automation list")
					}
					tt.Scroll(list.Center(), 0, 112)
					tt.Advance(250 * time.Millisecond)
				}
				if err := tt.Click("Weekly summary"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if !tt.HasText("0 10 * * 1") || app.automationUI.SelectedID != "weekly" {
					t.Fatal("selection did not change detail")
				}
				if err := tt.Click("Edit"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if !app.automationUI.Open || !tt.HasText("Weekly summary") {
					t.Fatal("editing lost list context")
				}
				app.automationUI.showEditor(false)
				app.automationUI.SelectedID = "daily"
				app.automationUI.refreshPage()
				tt.Frame()
				if dir := os.Getenv("GCODE_FEATURE_EVIDENCE"); dir != "" {
					tt.Advance(250 * time.Millisecond)
					if err := os.MkdirAll(dir, 0755); err != nil {
						t.Fatal(err)
					}
					f, err := os.Create(filepath.Join(dir, fmt.Sprintf("automation-workspace-%t-%d.png", dark, width)))
					if err != nil {
						t.Fatal(err)
					}
					err = png.Encode(f, tt.Image())
					closeErr := f.Close()
					if err != nil || closeErr != nil {
						t.Fatalf("image: %v %v", err, closeErr)
					}
				}
			})
		}
	}
}

func TestAutomationDeleteConfirmationEscapeRestoresSafeState(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("%s-900x600-20px", map[bool]string{false: "light", true: "dark"}[dark]), func(t *testing.T) {
			app := testApp(t)
			app.state.Settings.Appearance.Mode = "light"
			if dark {
				app.state.Settings.Appearance.Mode = "dark"
			}
			app.state.Settings.Appearance.FontSize = 20
			app.state.Automations = []contracts.Automation{{
				ID: "delete-escape-fixture", Name: "Delete escape fixture", Prompt: "echo safe", Cron: "0 10 * * 1", Timezone: "UTC", Enabled: true,
			}}
			app.automationUI.SelectedID = "delete-escape-fixture"
			app.navigate("automations")
			tt := ui.NewTester(app.View, 900, 600)

			if err := tt.Click("Delete"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if app.automationUI.DeleteID != "delete-escape-fixture" {
				t.Fatalf("delete confirmation did not open: %q", app.automationUI.DeleteID)
			}
			if !tt.HasText("Confirm delete") {
				t.Fatal("delete confirmation action is not visible")
			}
			captureFrostEvidence(t, tt, fmt.Sprintf("automation-delete-before-escape-%s", map[bool]string{false: "light", true: "dark"}[dark]))

			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if app.automationUI.DeleteID != "" {
				t.Fatalf("Escape left delete confirmation open: %q", app.automationUI.DeleteID)
			}
			if !tt.HasText("Delete") || tt.HasText("Confirm delete") {
				t.Fatal("Escape did not restore the ordinary delete action")
			}
			if len(app.state.Automations) != 1 || app.state.Automations[0].ID != "delete-escape-fixture" {
				t.Fatal("Escape changed the automation instead of only clearing confirmation")
			}
			captureFrostEvidence(t, tt, fmt.Sprintf("automation-delete-after-escape-%s", map[bool]string{false: "light", true: "dark"}[dark]))
		})
	}
}

func TestAutomationUsesAvailableWidth(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.state.Automations = []contracts.Automation{
		{ID: "one", Name: "Review", Prompt: "Check pending work", Cron: "0 9 * * 1-5", Timezone: "UTC"},
		{ID: "two", Name: "Weekly check", Prompt: "Review weekly changes", Cron: "0 9 * * 1", Timezone: "UTC", Enabled: true, NextAt: time.Now().Add(time.Hour)},
	}
	width := ui.NewSignal(float32(799))
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(app.palette.UI())
		ui.Column().Style(s.Width(width.Get), s.Height(s.Fill)).Children(func() { app.automationPage(width.Get) })
	}, 1320, 880)
	t.Cleanup(tt.Close)
	for _, w := range []float32{799, 800, 620, 1100} {
		width.Set(w)
		tt.Frame()
		list, ok := tt.Find("All")
		edit, present := tt.Find("Edit")
		if !ok || !present || edit.W <= 0 || edit.H <= 0 || edit.X+edit.W > w || (edit.X > list.X+200) != (w >= 800) {
			t.Fatalf("workspace width %g: filter=%+v action=%+v", w, list, edit)
		}
		t.Logf("width %g: filter=%+v action=%+v", w, list, edit)
	}
	app.OpenRoute("automations")
	page := ui.NewTester(app.View, 900, 600)
	t.Cleanup(page.Close)
	list, _ := page.Find("All")
	edit, ok := page.Find("Edit")
	if !ok || edit.X > list.X+200 || edit.Y <= list.Y || edit.Y+edit.H > 600 {
		t.Fatalf("narrow shell: filter=%+v edit=%+v", list, edit)
	}
	second, found := page.Find("Weekly check")
	if !found || second.H < 30 || second.Y+second.H > edit.Y {
		t.Fatalf("second task not visible in narrow list: %+v", second)
	}
	if err := page.Click("Weekly check"); err != nil {
		t.Fatal(err)
	}
	if app.automationUI.SelectedID != "two" {
		t.Fatal("second task did not receive the click")
	}
	if err := page.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	if !app.automationUI.Open || app.automationUI.Draft.ID != "two" {
		t.Fatal("wrong selected automation")
	}
}
