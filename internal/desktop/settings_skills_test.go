package desktop

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/mcp"
	"gcode/internal/resources"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestMarkdownResourcesDiscoveredAndRefreshed(t *testing.T) {
	for _, tc := range []struct {
		page, language, dir, name, shortcut, description string
		narrow                                           bool
	}{
		{"Skills", "zh-CN", "skills/review", "SKILL.md", "/skill:review", "审查变更", true},
		{"Commands", "en", "prompts", "review.md", "/review", "Review source", false},
	} {
		t.Run(tc.page, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			app, _ := settingsTestApp(t)
			app.route, app.section = "settings", tc.page
			app.state.Settings.General.Language = tc.language
			app.saveSettings()
			width := float32(1120)
			if tc.narrow {
				width = 560
			}
			app.palette = design.Palette("gcode-light", tc.narrow)
			tt := ui.NewTester(func() {
				c := ui.Current()
				theme := app.palette.UI()
				theme.FontSize = 20
				c.SetTheme(theme)
				app.settingsView()
			}, width, 650)
			tt.SetLocale(tc.language)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if app.errorText != "" {
					t.Fatal(app.errorText)
				}
			}
			path := filepath.Join(app.state.Runtime.ConfigDirectory, tc.dir, tc.name)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("---\nname: review\ndescription: "+tc.description+"\n---\nReview $ARGUMENTS\n"), 0600); err != nil {
				t.Fatal(err)
			}
			click(app.t("Refresh"))
			if !tt.HasText(tc.shortcut) || !tt.HasText(tc.description) {
				t.Fatalf("resource missing after refresh: %s, %s", tc.shortcut, tc.description)
			}
			pressDuringTranscriptUpdate(t, tt, app, app.t("View")+" "+tc.shortcut)
			if _, ok := tt.AccessByRole(ui.RoleDialog, tc.shortcut); !ok || !tt.HasText(path) {
				t.Fatalf("missing resource details for %s", path)
			}
			for _, label := range []string{"Open file", "Copy path", "Close dialog"} {
				bounds, ok := tt.Find(app.t(label))
				if !ok || bounds.W <= 0 || bounds.H <= 0 || bounds.X < 0 || bounds.X+bounds.W > width || bounds.Y+bounds.H > 650 {
					t.Fatalf("clipped details control %s: %+v", label, bounds)
				}
			}
			click(app.t("Close dialog"))
			click(app.t("Search " + tc.page))
			tt.Type("not-present")
			tt.Frame()
			if tt.HasText(tc.description) {
				t.Error("search did not filter resource")
			}
		})
	}
}

func TestRemoteMarkdownResourceUsesHostPath(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.state.Runtime.Remote = true
	app.state.UserResources.Commands = []contracts.MarkdownResource{{Name: "review", Path: "/host/prompts/review.md"}}
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(app.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(app.commandSettings)
	}, 700, 600)
	if err := tt.Click("View /review"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("Open file"); ok || !tt.HasText("/host/prompts/review.md") {
		t.Fatal("remote resources must show the host path without opening it on the client")
	}
}

func TestResourceDirectoryConsentAndRemovalWithRealCore(t *testing.T) {
	for _, tc := range []struct {
		title, consent string
		draw           func(*App)
		stored         func(resources.Settings, mcp.Settings) []string
	}{
		{"Add skill directory", "", (*App).skillSettings, func(s resources.Settings, _ mcp.Settings) []string { return s.SkillRoots }},
		{"Trust hook directory", "Allow this directory’s hooks to run commands on the host.", (*App).hookSettings, func(s resources.Settings, _ mcp.Settings) []string { return s.HookRoots }},
		{"Trust MCP project", "Allow .gcode/mcp.json in this project to start programs and connect to servers.", (*App).mcpSettings, func(_ resources.Settings, s mcp.Settings) []string { return s.TrustedProjects }},
	} {
		t.Run(tc.title, func(t *testing.T) {
			home, dir := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			root, err := filepath.EvalSymlinks(dir)
			if err != nil {
				t.Fatal(err)
			}
			skill := filepath.Join(root, "skills", "review", "SKILL.md")
			hook := filepath.Join(root, "hooks", "hooks.json")
			for _, path := range []string{skill, hook} {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(skill, []byte("---\nname: review\ndescription: Check source\n---\nRead supporting files."), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(hook, []byte(`{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo inspected"}]}]}}`), 0600); err != nil {
				t.Fatal(err)
			}
			app, core := settingsTestApp(t)
			app.projectID = ""
			tt := ui.NewTester(func() {
				ui.Current().SetTheme(app.palette.UI())
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(12)).Children(func() { tc.draw(app) })
				app.settingsRemovalDialog()
			}, 640, 650)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if app.errorText != "" {
					t.Fatal(app.errorText)
				}
			}
			roots := func() []string {
				t.Helper()
				config := app.state.Runtime.ConfigDirectory
				files, err := resources.ReadSettings(config)
				if err != nil {
					t.Fatal(err)
				}
				servers, err := mcp.ReadSettings(config, "")
				if err != nil {
					t.Fatal(err)
				}
				return tc.stored(files, servers)
			}
			click(tc.title)
			click("Directory path")
			tt.Type(root)
			tt.Frame()
			checkDisabled := func(disabled bool) {
				t.Helper()
				save, ok := tt.AccessByRole(ui.RoleButton, "Save")
				if !ok || save.Disabled != disabled {
					t.Fatalf("save disabled = %v, want %v", save.Disabled, disabled)
				}
			}
			if tc.consent != "" {
				checkDisabled(true)
				click(tc.consent)
				checkDisabled(false)
				click("Directory path")
				tt.Key(0, ui.KeyEnd)
				tt.Type(string(filepath.Separator))
				tt.Frame()
				checkDisabled(true)
				click(tc.consent)
			}
			checkDisabled(false)
			click("Save")
			if !slices.Equal(roots(), []string{root}) {
				t.Fatalf("root not saved: %v, %s", roots(), app.capabilityUI.editorError)
			}
			if tc.title != "Trust MCP project" {
				if got := desktopSnapshot(t, core).UserResources.Skills; len(got) != 1 || got[0].Path != skill {
					t.Fatalf("skill not discovered: %+v", got)
				}
			}
			pressDuringTranscriptUpdate(t, tt, app, "Remove "+root)
			holdDelete(t, tt, "Confirm delete")
			if len(roots()) != 0 {
				t.Fatalf("directory still registered: %v", roots())
			}
			if _, err := os.Stat(skill); err != nil {
				t.Fatalf("removing a directory must leave user files intact: %v", err)
			}
		})
	}
}

func TestHookDirectoryValidationRetainsDraft(t *testing.T) {
	app, _ := settingsTestApp(t)
	dir := t.TempDir()
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(app.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(12)).Children(app.hookSettings)
	}, 720, 620)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("Trust hook directory")
	click("Directory path")
	tt.Type(dir)
	tt.Frame()
	click("Allow this directory’s hooks to run commands on the host.")
	click("Save")
	if app.capabilityUI.editorError == "" || app.errorText != "" || !tt.HasText(app.capabilityUI.editorError) {
		t.Fatalf("missing validation feedback: %s", app.capabilityUI.editorError)
	}
	if err := os.Mkdir(filepath.Join(dir, "hooks"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hooks", "hooks.json"), []byte(`{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo checked"}]}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	click("Save")
	if app.capabilityUI.editorError != "" || len(app.state.UserResources.HookRoots) != 1 {
		t.Fatalf("retry lost directory: %s", app.capabilityUI.editorError)
	}
}
