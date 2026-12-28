package desktop

import (
	"strings"
	"testing"
	"unicode/utf8"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/diagnostics"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestRequestInspectorNarrowAndCopyAll(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			t.Setenv("USERPROFILE", dir)
			app := testApp(t)
			settings := desktopSnapshot(t, app.service).Settings
			settings.General.RecordModelWire = true
			desktopExecute(t, app.service, contracts.UpdateSettings{Settings: &settings})
			id := app.state.Sessions[0].ID
			desktopExecute(t, app.service, contracts.SendMessage{SessionID: id, Text: "token=private-test " + strings.Repeat("细节🔎", 1200), ModelID: "local/assistant"})
			awaitDesktopSnapshot(t, app.service, id, func(state contracts.Snapshot) bool {
				return len(state.Runs) > 0 && state.Sessions[state.SessionIndex(id)].LastOutcome == "completed"
			})
			captures := app.service.(contracts.DiagnosticsService)
			list, err := captures.ListModelRequests(t.Context(), diagnostics.RequestQuery{})
			records := list.Records
			if err != nil || len(records) != 1 {
				t.Fatalf("records %d: %v", len(records), err)
			}
			record := records[0]
			content, err := captures.ReadModelRequest(t.Context(), record.ID, diagnostics.History)
			if err != nil || len(content) < 8192 || strings.Contains(content, "private-test") {
				t.Fatalf("history: %v", err)
			}
			pages := requestPages(content)
			if strings.Join(pages, "") != content {
				t.Fatal("history incomplete")
			}
			for _, page := range pages {
				if !utf8.ValidString(page) {
					t.Fatal("split a character")
				}
			}
			app.state.Settings.General.Language = "zh-CN"
			app.state.Settings.Appearance.ReduceMotion = true
			app.palette = design.Palette("gcode", mode == "dark")
			theme := app.palette.UI()
			theme.FontSize = 20
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(theme)
				c.Root().Style(s.Font(theme.Font), s.FontSize(20), s.Background(theme.Background), s.TextColor(theme.Text))
				app.modelRequestsButton()
			}, 560, 750)
			tt.SetLocale("zh-CN")
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			click(app.t("View requests"))
			click(record.Provider + "/" + record.Model)
			if !tt.HasText("供应商返回用量") || tt.HasText("供应商用量占比") {
				t.Fatal("request usage must display reported counters")
			}
			for _, tab := range []string{"Summary", "System prompt", "Tool definitions", "Message history", "Raw request"} {
				bounds, ok := tt.Find(app.t(tab))
				if !ok || bounds.X < 0 || bounds.X+bounds.W > 560 {
					t.Fatalf("%s: %+v", tab, bounds)
				}
			}
			click(app.t("Message history"))
			click(app.t("Next page"))
			click(app.t("Copy all"))
			if tt.Clipboard() != content {
				t.Fatal("copy omitted part of the redacted history")
			}
			click(app.t("Back to list"))
			click(app.t("Close dialog"))
			tt.Frame()
			if tt.HasText(record.Provider + "/" + record.Model) {
				t.Fatal("request remains visible")
			}
		})
	}
}

func TestRequestInspectorDiskNotice(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			app := testApp(t)
			app.state.Settings.General.Language = "zh-CN"
			app.palette = design.Palette("gcode", mode == "dark")
			theme := app.palette.UI()
			theme.FontSize = 20
			for _, disk := range []diagnostics.DiskState{diagnostics.DiskNormal, diagnostics.DiskLimited, diagnostics.DiskPaused, diagnostics.DiskUnknown} {
				r := requestInspector{requests: diagnostics.RequestList{Disk: disk}}
				var message string
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(theme)
					c.Root().Style(s.Font(theme.Font), s.FontSize(20), s.Background(theme.Background), s.TextColor(theme.Text))
					message = requestDiskNotice(disk)
					r.list(app, &requestPage{})
				}, 430, 340)
				tt.SetLocale("zh-CN")
				tt.Frame()
				empty := app.t("No requests recorded. Enable detailed diagnostics and send a message.")
				if tt.HasText(empty) != (disk == diagnostics.DiskNormal) {
					t.Errorf("unexpected empty state for %s", disk)
				}
				if disk == diagnostics.DiskNormal {
					if message != "" {
						t.Error("notice on healthy disk")
					}
					continue
				}
				status, ok := tt.AccessByRole(ui.RoleStatus, message)
				if !ok || status.Bounds.H <= 0 {
					t.Fatalf("disk state %s was not announced", disk)
				}
				summary, ok := tt.Find(app.t("No requests recorded."))
				if !ok || summary.H <= 0 || summary.Y < status.Bounds.Y+status.Bounds.H || summary.Y+summary.H > 340 {
					t.Fatalf("disk notice obscures the empty list: notice=%+v summary=%+v", status.Bounds, summary)
				}
				bounds, ok := tt.Find(message)
				if !ok || !strings.Contains(message, "磁盘") || bounds.X < 0 || bounds.X+bounds.W > 430 || bounds.Y+bounds.H > 340 {
					t.Fatalf("%s notice %q: %+v", disk, message, bounds)
				}
			}
		})
	}
}
