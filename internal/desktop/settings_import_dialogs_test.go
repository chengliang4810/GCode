package desktop

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSettingsImportRejectsInvalidObjects(t *testing.T) {
	tests := []struct {
		name string
		json string
	}{
		{name: "null", json: "null"},
		{name: "array", json: "[]"},
		{name: "multiple", json: `{"name":"tools","transport":"stdio","command":"node"} {}`},
		{name: "unknown fields", json: `{"name":"tools","transport":"stdio","command":"node","project":"elsewhere"}`},
		{name: "missing transport", json: `{"name":"review"}`},
		{name: "missing server command", json: `{"name":"tools","transport":"stdio"}`},
		{name: "unknown transport", json: `{"name":"tools","transport":"websocket","url":"https://example.test"}`},
		{name: "ambiguous server", json: `{"name":"tools","transport":"http","url":"https://example.test","command":"node"}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s := settingsImportState{id: "fresh-id", json: test.json}
			if _, err := s.command(); err == nil {
				t.Fatal("invalid import accepted")
			}
		})
	}
}

func TestSettingsImportAlwaysCreatesNewResource(t *testing.T) {
	app, core := settingsTestApp(t)
	existing := contracts.MCPServerInput{ID: "existing-mcp", Name: "existing", Command: "old", Transport: "stdio", Enabled: true}
	app.dispatch(contracts.EditResource{Action: contracts.SaveMCP, Resource: &contracts.ResourceInput{MCP: &existing}})
	app.openSettingsImport()
	app.settingsImport.json = `{"id":"existing-mcp","name":"tools","transport":"stdio","command":"node","args":["server.js"],"env":{"TOKEN":"import-secret"},"enabled":true}`
	importedID := app.settingsImport.id
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { ui.Text("Settings") })
		app.settingsImportDialog()
	}, 1000, 800)
	if err := tt.Click("Import"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if app.settingsImport.open || app.settingsImport.json != "" {
		t.Fatalf("successful MCP import retained credentials: %+v", app.settingsImport)
	}
	snapshot, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.UserResources.MCPServers) != 2 {
		t.Fatalf("MCP import overwrote an existing server: %+v", snapshot.UserResources.MCPServers)
	}
	for _, server := range snapshot.UserResources.MCPServers {
		switch server.ID {
		case importedID:
			if server.Name != "tools" || server.Exposure != "deferred" || len(server.EnvKeys) != 1 || server.EnvKeys[0] != "TOKEN" {
				t.Fatalf("MCP import not persisted: %+v", server)
			}
		case existing.ID:
			if server.Command != existing.Command || server.Name != existing.Name {
				t.Fatalf("import modified an existing server: %+v", server)
			}
		default:
			t.Fatalf("unexpected server ID: %s", server.ID)
		}
	}
}

func TestSettingsImportFailureRetainsDraftAndIgnoresStaleCompletion(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.openSettingsImport()
	text := `{"name":"invalid name","transport":"stdio","command":"node","env":{"TOKEN":"retry-secret"}}`
	app.settingsImport.json = text
	app.saveSettingsImport()
	if !app.settingsImport.open || app.settingsImport.json != text || app.settingsImport.errorText == "" || app.settingsImport.pendingID != "" {
		t.Fatalf("failed import lost its draft: %+v", app.settingsImport)
	}
	oldID := app.settingsImport.id
	app.openSettingsImport()
	newID := app.settingsImport.id
	app.settingsImportCommandFinished(contracts.EditResource{
		Action:   contracts.SaveMCP,
		Resource: &contracts.ResourceInput{MCP: &contracts.MCPServerInput{ID: oldID}},
	}, errors.New("old failure"))
	if app.settingsImport.id != newID || app.settingsImport.errorText != "" {
		t.Fatal("stale import completion modified the new draft")
	}
}

func TestSettingsImportDialogValidatesBeforeDispatchAndCancels(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.openSettingsImport()
	app.settingsImport.json = "null"
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { ui.Text("Settings") })
		app.settingsImportDialog()
	}, 1000, 800)
	if err := tt.Click(app.t("Import")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !app.settingsImport.open || !strings.Contains(app.settingsImport.errorText, "JSON object") {
		t.Fatalf("invalid JSON was not retained in the modal: %+v", app.settingsImport)
	}
	if !tt.HasText(app.settingsImport.errorText) {
		t.Fatal("the open modal did not display the validation error")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if app.settingsImport.open || app.settingsImport.json != "" || tt.HasText(app.t("Configuration JSON")) {
		t.Fatal("cancel did not dismiss and clear the import")
	}
}

func TestSettingsImportToolbarOpensModalInBothLanguages(t *testing.T) {
	for _, language := range []string{"en", "zh-CN"} {
		t.Run(language, func(t *testing.T) {
			app, _ := settingsTestApp(t)
			app.state.Settings.General.Language = language
			app.route, app.section = "settings", "MCP servers"
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { app.settingsView() })
			}, 1100, 850)
			tt.SetLocale(language)
			if err := tt.Click(app.t("Import")); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !app.settingsImport.open || !tt.HasText(app.t("Import MCP server")) {
				t.Fatalf("toolbar did not open the matching modal: %+v", app.settingsImport)
			}
			for _, label := range []string{"Configuration JSON", "Cancel", "Close dialog"} {
				bounds, ok := tt.Find(app.t(label))
				if !ok || bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > 1100 || bounds.Y+bounds.H > 850 {
					t.Fatalf("modal control is absent or clipped: %s %+v", label, bounds)
				}
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if app.settingsImport.open || app.settingsImport.json != "" {
				t.Fatal("Escape did not dismiss and clear the import draft")
			}
		})
	}
}
