package desktop

import (
	"context"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gcode/internal/contracts"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestResourceDraftParsingRejectsInvalidJSON(t *testing.T) {
	for _, value := range []string{"null", "[]", `{"key":true}`, `{"key":"value"} trailing`} {
		t.Run("object-"+value, func(t *testing.T) {
			if _, err := parseStringMap(value); err == nil {
				t.Fatal("invalid object accepted")
			}
		})
	}
	for _, value := range []string{"null", `{"key":"value"}`, `["ok",false]`, `["a"] []`} {
		t.Run("args-"+value, func(t *testing.T) {
			if _, err := parseStringArgs(value); err == nil {
				t.Fatal("invalid arguments accepted")
			}
		})
	}
	args, err := parseStringArgs(`["--path","C:\\directory with spaces",""]`)
	if err != nil || len(args) != 3 || args[1] != `C:\directory with spaces` || args[2] != "" {
		t.Fatalf("lossy arguments: %#v %v", args, err)
	}
}

func pressDuringTranscriptUpdate(t *testing.T, tt *ui.Tester, app *App, label string) {
	t.Helper()
	bounds, ok := tt.Find(label)
	if !ok {
		t.Fatalf("missing action %q", label)
	}
	point := ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2}
	tt.Press(point, 0)
	app.publishTranscriptUpdates()
	tt.Frame()
	tt.Release(point)
	tt.Frame()
}

func TestSettingsFormsUseModalAndPreserveBackgroundList(t *testing.T) {
	for _, test := range []struct {
		section, add, field, edit, editTitle string
		draw                                 func(*App)
		fill                                 func(*App)
	}{
		{"Subagents", "Add subagent", "Subagent name", "Edit subagent Navigator", "Edit subagent", (*App).subagentSettings, func(app *App) {
			app.runtimeUI.subagent.Name = "Navigator"
			app.runtimeUI.subagent.Description = "Exercise form navigation"
			app.runtimeUI.subagent.Prompt = "Inspect the supplied files."
		}},
		{"MCP servers", "Add MCP server", "Server name", "Edit navigator", "Edit MCP server", (*App).mcpSettings, func(app *App) {
			app.capabilityUI.mcp.Name = "navigator"
			app.capabilityUI.mcp.Command = "node"
		}},
		{"Hooks", "Add hook", "Hook name", "Edit Navigator", "Edit hook", (*App).hookSettings, func(app *App) {
			app.capabilityUI.hook.Name = "Navigator"
			app.capabilityUI.hook.Command = "echo inspected"
		}},
	} {
		t.Run(test.section, func(t *testing.T) {
			app, _ := settingsTestApp(t)
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16), style.Gap(12)).Children(func() { test.draw(app) })
			}, 1000, 1200)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			assertList := func() {
				t.Helper()
				if _, ok := tt.Find("Search " + test.section); !ok {
					t.Fatal("return did not restore the list toolbar")
				}
				if _, ok := tt.Find(test.field); ok {
					t.Fatal("closed form remains in the list")
				}
			}
			assertForm := func() {
				t.Helper()
				if _, ok := tt.Find("Search " + test.section); !ok {
					t.Fatal("opening the modal removed the background list")
				}
				if _, ok := tt.AccessByRole(ui.RoleDialog, test.add); !ok {
					t.Fatal("editor has no modal dialog")
				}
				if _, ok := tt.AccessByRole(ui.RoleTextField, "Search "+test.section); ok {
					t.Fatal("background search is still accessible while modal is open")
				}
				if _, ok := tt.Find(test.field); !ok || !tt.HasText(test.add) {
					t.Fatal("form is missing its fields or create title")
				}
			}
			assertList()
			click(test.add)
			assertForm()
			test.fill(app)
			tt.Frame()
			click("Close dialog")
			assertList()
			click(test.add)
			assertForm()
			click("Cancel")
			assertList()
			click(test.add)
			test.fill(app)
			tt.Frame()
			click("Save")
			if app.errorText != "" {
				t.Fatal(app.errorText)
			}
			assertList()
			pressDuringTranscriptUpdate(t, tt, app, test.edit)
			if _, ok := tt.AccessByRole(ui.RoleDialog, test.editTitle); !ok {
				t.Fatal("existing row did not open an edit modal")
			}
			click("Close dialog")
			assertList()
		})
	}
}

func TestUserSettingsResourceCRUDWithRealCore(t *testing.T) {
	app, core := settingsTestApp(t)
	page := ui.NewSignal("MCP servers")
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(style.Width(style.Fill), style.Padding(16), style.Gap(12)).Children(func() {
			ui.DynamicOn(page.Get, func(page string) {
				switch page {
				case "MCP servers":
					app.mcpSettings()
				case "Hooks":
					app.hookSettings()
				}
			})
		})
		app.settingsRemovalDialog()
	}, 900, 1100)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if app.errorText != "" {
			t.Fatalf("%s: %s", label, app.errorText)
		}
	}
	snapshot := func() contracts.Snapshot {
		t.Helper()
		s, err := core.Snapshot(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	click("Add MCP server")
	click("Tool visibility")
	click("Always available")
	app.capabilityUI.mcp.Name = "localtools"
	app.capabilityUI.mcp.Command = "node"
	app.capabilityUI.mcpArgs = `["server.js","space value"]`
	app.capabilityUI.mcpEnv = `{"TOKEN":"very-secret"}`
	tt.Frame()
	click("Save")
	if got := snapshot().UserResources.MCPServers; len(got) != 1 || got[0].Name != "localtools" || got[0].Exposure != "direct" || !slices.Equal(got[0].Args, []string{"server.js", "space value"}) || !slices.Equal(got[0].EnvKeys, []string{"TOKEN"}) {
		t.Fatalf("MCP not saved: %+v", got)
	}
	click("Edit localtools")
	if app.capabilityUI.mcpEnv != "" {
		t.Fatal("saved credentials leaked into editor")
	}
	click("Edit JSON")
	if app.capabilityUI.mcpJSON == "" || tt.HasText("very-secret") {
		t.Fatal("invalid JSON editor or leaked secret")
	}
	click("Edit JSON")
	click("Cancel")
	click("Enable localtools")
	if snapshot().UserResources.MCPServers[0].Enabled {
		t.Fatal("MCP toggle not saved")
	}
	click("Remove localtools")
	holdDelete(t, tt, "Confirm delete")
	if len(snapshot().UserResources.MCPServers) != 0 {
		t.Fatal("MCP delete not saved")
	}

	page.Set("Hooks")
	tt.Frame()
	click("Add hook")
	app.capabilityUI.hook.Name = "Audit"
	app.capabilityUI.hook.Command = "echo audit"
	app.capabilityUI.hookTimeout = "0.25"
	tt.Frame()
	click("Hook event")
	click("Hook event PostToolUse")
	click("Save")
	if got := snapshot().Settings.Hooks; len(got) != 1 || got[0].Event != contracts.HookPostToolUse || got[0].TimeoutSeconds != 0.25 {
		t.Fatalf("hook not saved: %+v", got)
	}
	click("Enable Audit")
	if snapshot().Settings.Hooks[0].Enabled {
		t.Fatal("hook toggle not saved")
	}
	click("Remove Audit")
	holdDelete(t, tt, "Confirm delete")
	if len(snapshot().Settings.Hooks) != 0 {
		t.Fatal("hook delete not saved")
	}
}

func TestResourceSaveFailureRetainsCurrentDraft(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.editMCP(nil)
	app.capabilityUI.mcp.Name = "invalid name"
	app.capabilityUI.mcp.Command = "node"
	app.capabilityUI.mcpEnv = `{"TOKEN":"retry-secret"}`
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.mcpSettings() }, 900, 1100)
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	if app.capabilityUI.editorError == "" || app.errorText != "" || !resourceEditorVisibility(&app.capabilityUI.mcpOpen).Peek() || app.capabilityUI.mcp.Name != "invalid name" || app.capabilityUI.mcpEnv != `{"TOKEN":"retry-secret"}` {
		t.Fatalf("failed draft or inline error lost: %+v, global error=%q", app.capabilityUI, app.errorText)
	}
	old := contracts.EditResource{Action: contracts.SaveMCP, Resource: &contracts.ResourceInput{MCP: &contracts.MCPServerInput{ID: app.capabilityUI.mcp.ID}}}
	app.editMCP(nil)
	id := app.capabilityUI.mcp.ID
	app.capabilityCommandFinished(old, context.Canceled)
	if app.capabilityUI.mcp.ID != id || app.capabilityUI.editorError != "" {
		t.Fatal("late failure replaced a new draft")
	}
}

func TestMCPModalClearsPrivateFieldsOnCancel(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.editMCP(nil)
	app.capabilityUI.mcp.Name = "test"
	app.capabilityUI.mcp.Command = "node"
	app.capabilityUI.mcpEnv = `{"TOKEN":"secret"}`
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(app.palette.UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(app.mcpSettings)
	}, 960, 960)
	for _, label := range []string{"Edit JSON", "Edit JSON", "Cancel"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	draft := app.capabilityUI
	if draft.mcpEnv != "" || draft.mcpJSON != "" || draft.mcp.Env != nil || draft.mcp.Headers != nil {
		t.Fatal("private values retained after cancelling")
	}
}

func TestMCPModalJSONValidationRetainsEditor(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.editMCP(nil)
	app.capabilityUI.mcp.Name = "json-editor"
	app.capabilityUI.mcp.Command = "node"
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16), style.Gap(12)).Children(func() { app.mcpSettings() })
	}, 1000, 1000)
	if err := tt.Click("Edit JSON"); err != nil {
		t.Fatal(err)
	}
	app.capabilityUI.mcpJSON = `{"name":`
	tt.Frame()
	for _, action := range []string{"Edit JSON", "Save"} {
		app.capabilityUI.editorError = ""
		tt.Frame()
		if err := tt.Click(action); err != nil {
			t.Fatal(err)
		}
		if app.capabilityUI.editorError == "" || app.errorText != "" || !resourceEditorVisibility(&app.capabilityUI.mcpOpen).Peek() || !app.capabilityUI.mcpJSONMode || app.capabilityUI.mcpJSON != `{"name":` {
			t.Fatalf("%s discarded the invalid JSON draft", action)
		}
		if _, ok := tt.AccessByRole(ui.RoleDialog, "Add MCP server"); !ok {
			t.Fatal("invalid JSON closed the modal")
		}
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Search MCP servers"); !ok {
		t.Fatal("cancel did not return to the list")
	}
}

func TestSubagentUserControlsPersist(t *testing.T) {
	app, core := settingsTestApp(t)
	profile := app.state.Settings.Subagents[0]
	app.editSubagent(&profile)
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.subagentSettings() }, 1000, 1200)
	for _, label := range []string{"Use project instructions", "All default tools", "Available tools read"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := snapshot.Settings.Subagents[0]
	if !got.SkipProjectInstructions || !slices.Equal(got.Tools, customSubagentTools[1:]) {
		t.Fatalf("subagent controls not saved: %+v", got)
	}
	if err := tt.Click("Enable " + profile.ID); err != nil {
		t.Fatal(err)
	}
	snapshot, err = core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.Settings.Subagents[0].Disabled {
		t.Fatal("subagent disable not saved")
	}
	explore := snapshot.Settings.Subagents[1]
	app.editSubagent(&explore)
	tt.Frame()
	if _, ok := tt.Find("Available tools Bash"); ok {
		t.Fatal("read-only profile exposes shell permission")
	}
}

func TestSettingsEditorSaveFailureRetainsDraft(t *testing.T) {
	for _, page := range []string{"Hooks", "Subagents"} {
		t.Run(page, func(t *testing.T) {
			app, _ := settingsTestApp(t)
			path := filepath.Join(app.state.Runtime.ConfigDirectory, "settings.json")
			if err := os.Rename(path, path+".saved"); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			if page == "Hooks" {
				app.editHook(nil)
				app.capabilityUI.hook.Name = "Keep this hook"
				app.capabilityUI.hook.Command = "echo retained"
			} else {
				app.editSubagent(nil)
				app.runtimeUI.subagent.Name = "Keep this agent"
				app.runtimeUI.subagent.Description = "Retain failed settings"
				app.runtimeUI.subagent.Prompt = "Do not lose this draft."
			}
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				if page == "Hooks" {
					app.hookSettings()
				} else {
					app.subagentSettings()
				}
			}, 1000, 1200)
			if err := tt.Click("Save"); err != nil {
				t.Fatal(err)
			}
			if page == "Hooks" {
				if app.capabilityUI.editorError == "" || app.errorText != "" {
					t.Fatal("hook save error was not scoped to the editor")
				}
				if _, ok := tt.AccessByRole(ui.RoleAlert, app.capabilityUI.editorError); !ok {
					t.Fatal("hook save error is not shown in the editor")
				}
				if !resourceEditorVisibility(&app.capabilityUI.hookOpen).Peek() || app.capabilityUI.hook.Name != "Keep this hook" || app.capabilityUI.hook.Command != "echo retained" {
					t.Fatal("hook draft lost after failure")
				}
				if len(app.state.Settings.Hooks) != 0 {
					t.Fatal("failed hook projected as persisted")
				}
			} else {
				if app.runtimeUI.subagentError == "" || app.errorText != "" {
					t.Fatal("subagent settings failure was not scoped to the editor")
				}
				if _, ok := tt.AccessByRole(ui.RoleAlert, app.runtimeUI.subagentError); !ok {
					t.Fatal("subagent save error is not shown in the editor")
				}
				if !app.runtimeUI.subagentVisibility().Peek() || app.runtimeUI.subagent.Name != "Keep this agent" || app.runtimeUI.subagent.Prompt != "Do not lose this draft." {
					t.Fatal("subagent draft lost after failure")
				}
				if slices.ContainsFunc(app.state.Settings.Subagents, func(profile contracts.SubagentProfile) bool { return profile.Name == "Keep this agent" }) {
					t.Fatal("failed profile projected as persisted")
				}
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(path+".saved", path); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if err := tt.Click("Save"); err != nil {
				t.Fatal(err)
			}
			state := desktopSnapshot(t, app.service)
			if page == "Hooks" && !slices.ContainsFunc(state.Settings.Hooks, func(h contracts.HookRule) bool { return h.Name == "Keep this hook" }) ||
				page == "Subagents" && !slices.ContainsFunc(state.Settings.Subagents, func(p contracts.SubagentProfile) bool { return p.Name == "Keep this agent" }) {
				t.Fatalf("retry did not save the %s draft", page)
			}
		})
	}
}

func TestUserResourceSettingsRenderBothLanguages(t *testing.T) {
	for _, language := range []string{"en", "zh-CN"} {
		t.Run(language, func(t *testing.T) {
			app, _ := settingsTestApp(t)
			app.state.Settings.General.Language = language
			app.route = "settings"
			app.section = "MCP servers"
			app.state.UserResources.MCPServers = []contracts.MCPServer{{ID: "sample", Name: "localtools", Command: "node", Args: []string{"server.js"}, Transport: "stdio", Exposure: "deferred", Enabled: true, Test: contracts.MCPTestResult{State: "ready", Tools: []contracts.MCPToolSummary{{Name: "lookup"}}}}}
			app.editMCP(&app.state.UserResources.MCPServers[0])
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
					ui.Column().Style(style.Width(220), style.Height(style.Fill)).Children(func() { app.settingsNavigation() })
					app.settingsView()
				})
			}, 1100, 940)
			tt.SetLocale(language)
			for _, label := range []string{"Model settings", "Subagents", "MCP servers", "Skills", "Commands", "Hooks"} {
				if _, ok := tt.Find(app.t(label)); !ok {
					t.Errorf("missing user settings navigation %s", label)
				}
			}
			if tt.HasText("Project") || tt.HasText("项目级") {
				t.Fatal("unexpected project settings")
			}
			directory := os.Getenv("GCODE_SETTINGS_EVIDENCE")
			if directory == "" {
				return
			}
			if err := os.MkdirAll(directory, 0755); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(directory, "settings-resources-"+language)
			file, err := os.Create(path + ".png")
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(file, tt.Image()); err != nil {
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			data, _ := json.MarshalIndent(map[string]any{"renderer": "MyGo ui.NewTester; not native-window or visual parity acceptance", "language": language, "width": 1100, "height": 940}, "", "  ")
			if err := os.WriteFile(path+".json", append(data, '\n'), 0644); err != nil {
				t.Fatal(err)
			}
		})
	}
}
