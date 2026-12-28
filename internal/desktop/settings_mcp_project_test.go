package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/mcp"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestMCPProjectSettingsScopeAndPromptMenu(t *testing.T) {
	core := desktopCore(t)
	cwd := t.TempDir()
	desktopExecute(t, core, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: cwd}})
	global := contracts.MCPServerInput{ID: "global", Name: "inherited", Transport: "stdio", Command: "global-tool", Enabled: true}
	desktopExecute(t, core, contracts.EditResource{Action: contracts.SaveMCP, Resource: &contracts.ResourceInput{MCP: &global}})
	app, _ := settingsAppForCore(t, core)
	app.syncPromptResources()
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(app.palette.UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(12)).Children(app.mcpSettings)
		app.settingsRemovalDialog()
		app.settingsImportDialog()
	}, 680, 1030)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %s: %v, labels %v", label, err, tt.Texts())
		}
		tt.Frame()
		if app.errorText != "" || app.capabilityUI.editorError != "" {
			t.Fatalf("click %s: %s %s", label, app.errorText, app.capabilityUI.editorError)
		}
	}
	if _, ok := tt.Find("Scope"); ok {
		t.Fatal("untrusted project could edit MCP settings")
	}
	click("Trust MCP project")
	click("Allow .gcode/mcp.json in this project to start programs and connect to servers.")
	click("Save")
	click("Scope")
	click("Project")
	if app.capabilityUI.mcpScope == "" {
		t.Fatal("project scope not activated")
	}
	click("Edit inherited")
	if _, ok := tt.Find("Executable"); ok {
		t.Fatal("project override exposed the inherited endpoint")
	}
	click("Tool visibility")
	click("Hidden")
	click("Save")
	if got := app.promptChoices("@", "inherited", ""); len(got) != 0 {
		t.Fatalf("hidden override retained in menu: %+v", got)
	}
	click("Add MCP server")
	click("Server name")
	tt.Type("scoped")
	click("Executable")
	tt.Type("node")
	click("Environment (JSON object)")
	tt.Type(`{"TOKEN":"project-private"}`)
	click("Save")
	if got := app.promptChoices("@", "scoped", ""); len(got) != 1 || got[0].ref.Kind != "mcp" {
		t.Fatalf("new project server not in menu: %+v", got)
	}
	click("Import")
	app.settingsImport.json = `{"name":"extra","command":"program","transport":"stdio"}`
	click("Import")
	state := desktopSnapshot(t, core).UserResources
	if len(state.MCPServers) != 1 || len(state.ProjectMCPServers) != 3 || state.MCPServers[0].Exposure == "hidden" {
		t.Fatalf("unexpected projection: %+v", state)
	}
	bytes, err := os.ReadFile(filepath.Join(cwd, ".gcode", "mcp.json"))
	if err != nil || strings.Contains(string(bytes), "project-private") || strings.Contains(string(bytes), "global-tool") {
		t.Fatal("project settings leaked inherited endpoint or credential")
	}
	settings, err := mcp.ReadSettings(app.state.Runtime.ConfigDirectory, cwd)
	if err != nil || len(settings.Servers) != 3 || settings.Servers[2].Env["TOKEN"] != "project-private" {
		t.Fatalf("failed readback: %v %+v", err, settings.Warnings)
	}
	click("Remove inherited")
	holdDelete(t, tt, "Confirm delete")
	if got := app.promptChoices("@", "inherited", ""); len(got) != 1 {
		t.Fatalf("global server was not restored: %+v", got)
	}
	click("Scope")
	click("Global")
	if _, ok := tt.Find("Edit scoped"); ok {
		t.Fatal("global editor displayed project entries")
	}
	if _, ok := tt.Find("Edit inherited"); !ok {
		t.Fatal("global server was modified")
	}
}
