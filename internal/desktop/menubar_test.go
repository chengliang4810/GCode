package desktop

import (
	"bytes"
	"fmt"
	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMenuBarTaskProjection(t *testing.T) {
	now := time.Now()
	state := contracts.Snapshot{Sessions: []contracts.Session{
		{ID: "working", Status: contracts.Working, Unread: true, UpdatedAt: now},
		{ID: "waiting", Status: contracts.AwaitingInput, UpdatedAt: now.Add(time.Second)},
		{ID: "result", Status: contracts.Idle, Unread: true},
		{ID: "read", Status: contracts.Idle},
		{ID: "archived", Status: contracts.Idle, Unread: true, Archived: true},
		{ID: "child", Status: contracts.Working, SubagentType: "custom"},
	}}
	active := menuPanelTasks(state, true)
	unread := menuPanelTasks(state, false)
	if len(active) != 2 || active[0].ID != "waiting" || len(unread) != 1 || unread[0].ID != "result" {
		t.Fatalf("active=%+v unread=%+v", active, unread)
	}
}

func TestMenuBarViewsAndActions(t *testing.T) {
	for _, language := range []string{"en", "zh-CN"} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s-%t", language, dark), func(t *testing.T) {
				app := testApp(t)
				app.state.Settings.General.Language = language
				theme := "gcode-light"
				if dark {
					theme = "gcode-dark"
				}
				app.palette = design.Palette(theme, dark)
				sessionID := app.state.Sessions[0].ID
				now := time.Now()
				app.state.Sessions = []contracts.Session{{ID: sessionID, Title: "Review complete", Status: contracts.Idle, Unread: true}, {ID: "waiting", Title: "Approval needed", Status: contracts.AwaitingInput}}
				app.appUsage.generated = now
				app.appUsage.report = contracts.ApplicationUsageReport{Days: map[string]contracts.ApplicationUsageDay{now.Format("2006-01-02"): {Tokens: 1800, Turns: 2, Tools: 3, Models: map[string]contracts.ModelUsage{"local/model": {Tokens: 1800}}}}}
				tt := ui.NewTester(app.menuPanelView, 360, 520)
				tt.SetLocale(language)
				if !tt.HasText("Review complete") || !tt.HasText(app.t("Tasks and usage")) {
					t.Fatalf("missing overview: %v", tt.Texts())
				}
				for _, tab := range []string{"Unread", "In progress", "Usage today"} {
					if err := tt.Click(app.t(tab)); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					if tab == "In progress" && !tt.HasText("Approval needed") {
						t.Fatal("active task absent")
					}
					if tab == "Usage today" && !tt.HasText(app.t("Token today")) {
						t.Fatal("usage absent")
					}
					if dir := os.Getenv("GCODE_FEATURE_EVIDENCE"); dir != "" {
						if err := os.MkdirAll(dir, 0755); err != nil {
							t.Fatal(err)
						}
						f, err := os.Create(filepath.Join(dir, fmt.Sprintf("menubar-%s-%t-%s.png", language, dark, app.menuBar.selection().Peek())))
						if err != nil {
							t.Fatal(err)
						}
						err = png.Encode(f, tt.Image())
						closeErr := f.Close()
						if err != nil || closeErr != nil {
							t.Fatalf("image: %v %v", err, closeErr)
						}
					}
				}
				app.route = "chat"
				app.sessionID = sessionID
				app.draft = "keep draft"
				if err := tt.Click(app.t("Open GCode")); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if app.sessionID != sessionID || app.draft != "keep draft" {
					t.Fatal("open application discarded current task")
				}
				if err := tt.Click(app.t("Open usage statistics")); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if app.route != "settings" || app.section != "Usage statistics" {
					t.Fatal("summary did not open usage page")
				}
			})
		}
	}
}

func TestMenuBarSettingsAndIcon(t *testing.T) {
	app, core := settingsTestApp(t)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { app.appUsageSettings() })
	}, 1200, 1600)
	if err := tt.Click("Toggle Show tasks and usage in menu bar"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !state.Settings.MenuBar {
		t.Fatal("menu bar toggle did not persist")
	}
	data, err := assets.MenuBarIcon()
	if err != nil {
		t.Fatal(err)
	}
	image, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || image.Width != 32 || image.Height != 32 {
		t.Fatalf("template icon: %+v %v", image, err)
	}
}

func TestMenuBarPreviewTracksTrayAvailability(t *testing.T) {
	app := testApp(t)
	app.state.Settings.MenuBar = true
	tt := ui.NewTester(app.menuBarSettings, 760, 320)
	preview := app.menuBar.previewState()
	for _, state := range []menuBarPreview{{err: "Tray unavailable"}, {available: true}, {}} {
		preview.Set(state)
		tt.Frame()
		button, ok := tt.AccessByRole(ui.RoleButton, app.t("Open menu bar panel"))
		if !ok || button.Disabled == state.available || tt.HasText("Tray unavailable") != (state.err != "") {
			t.Fatalf("preview state=%+v button=%+v visible=%t text=%v", state, button, ok, tt.Texts())
		}
	}
}

func TestMenuBarOpenUsageTabFollowsRefresh(t *testing.T) {
	app := testApp(t)
	app.menuBar.selection().Set("today")
	tt := ui.NewTester(app.menuPanelView, 360, 520)
	app.appUsage.errorText = "Usage unavailable"
	app.appUsage.publish()
	tt.Frame()
	if !tt.HasText("Usage unavailable") {
		t.Fatalf("refresh error missing: %v", tt.Texts())
	}
	app.appUsage.errorText = ""
	app.appUsage.generated = time.Now()
	app.appUsage.report = contracts.ApplicationUsageReport{Days: map[string]contracts.ApplicationUsageDay{
		app.appUsage.generated.Format("2006-01-02"): {Tokens: 123},
	}}
	app.appUsage.publish()
	tt.Frame()
	if tt.HasText("Usage unavailable") || !tt.HasText("123") || !tt.HasText(app.t("Token today")) {
		t.Fatalf("usage tab did not recover: %v", tt.Texts())
	}
}

func TestMenuBarStatusShowsTodayTokens(t *testing.T) {
	app := testApp(t)
	app.state.Settings.General.Language = "en"
	now := time.Date(2026, 11, 18, 14, 0, 0, 0, time.Local)
	if title := app.menuBarUsageTitle(now); title != "—" {
		t.Fatalf("unknown reading=%q", title)
	}
	app.appUsage.generated = now
	app.appUsage.report = contracts.ApplicationUsageReport{Summary: contracts.ApplicationUsageSummary{Total: 900000}, Days: map[string]contracts.ApplicationUsageDay{now.Format("2006-01-02"): {Tokens: 1800}}}
	if title := app.menuBarUsageTitle(now); title != "1.8K Tokens" {
		t.Fatalf("not today's usage: %q", title)
	}
	if title := app.menuBarUsageTitle(now.AddDate(0, 0, 1)); title != "0 Tokens" {
		t.Fatalf("rollover=%q", title)
	}
	app.appUsage.errorText = "offline"
	if title := app.menuBarUsageTitle(now); title != "—" {
		t.Fatalf("failed reading=%q", title)
	}
}

func TestMenuBarUsageOmitsZeroModelGroups(t *testing.T) {
	for _, language := range []string{"en", "zh-CN"} {
		t.Run(language, func(t *testing.T) {
			app := testApp(t)
			app.state.Settings.General.Language = language
			now := time.Now()
			app.appUsage.generated = now
			app.menuBar.selection().Set("today")
			app.appUsage.report = contracts.ApplicationUsageReport{Days: map[string]contracts.ApplicationUsageDay{now.Format("2006-01-02"): {Tokens: 120, Turns: 1, Tools: 2, Models: map[string]contracts.ModelUsage{"": {Tokens: 0}, "unused/model": {Tokens: 0}, "provider/model": {Tokens: 120}}}}}
			tt := ui.NewTester(app.menuPanelView, 360, 520)
			tt.SetLocale(language)
			if tt.HasText(app.t("Unknown model")) || tt.HasText("unused/model") {
				t.Fatalf("zero group displayed: %v", tt.Texts())
			}
			if !tt.HasText("provider/model") || !tt.HasText("120") {
				t.Fatalf("recorded model usage lost: %v", tt.Texts())
			}
		})
	}
}
