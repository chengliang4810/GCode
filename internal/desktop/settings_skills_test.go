package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestGlobalSkillSettingsWithRealCore(t *testing.T) {
	for _, theme := range []struct {
		name     string
		dark     bool
		width    int
		language string
	}{
		{"narrow-dark", true, 900, "zh-CN"},
		{"wide-light", false, 1320, "en"},
	} {
		t.Run(theme.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			path := filepath.Join(home, ".agents", "skills", "review-global", "SKILL.md")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("---\nname: review-global\ndescription: External review skill\n---\nRead-only example."), 0600); err != nil {
				t.Fatal(err)
			}
			app, core := runtimeSettingsTestApp(t)
			app.route, app.section = "settings", "Skills"
			app.state.Settings.General.Language = theme.language
			app.saveSettings()
			palette := "gcode-light"
			if theme.dark {
				palette = "gcode-dark"
			}
			app.palette = design.Palette(palette, theme.dark)
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				app.settingsView()
			}, float32(theme.width), 650)
			tt.SetLocale(theme.language)
			click := func(label string) {
				t.Helper()
				target, ok := tt.AccessByRole(ui.RoleSwitch, label)
				if !ok {
					t.Fatalf("missing switch %q", label)
				}
				tt.ClickAt(ui.Point{X: target.Bounds.X + target.Bounds.W/2, Y: target.Bounds.Y + target.Bounds.H/2})
				tt.Frame()
				if app.errorText != "" {
					t.Fatal(app.errorText)
				}
			}
			state := func() contracts.GlobalSkillState {
				t.Helper()
				snapshot, err := core.Snapshot(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				return snapshot.UserResources.GlobalSkills
			}
			if !tt.HasText(app.t("Global skills")) || !tt.HasText(path) || !tt.HasText("External review skill") {
				t.Fatal("settings omitted global skill metadata")
			}
			item := fmt.Sprintf(app.t("Enable global skill %s"), "review-global")
			master := app.t("Load global skills")
			click(item)
			if !state().Items[0].Disabled {
				t.Fatal("individual toggle did not reach the core")
			}
			click(master)
			if !state().Disabled {
				t.Fatal("master toggle did not reach the core")
			}
			click(master)
			if got := state(); got.Disabled || !got.Items[0].Disabled {
				t.Fatal("re-enabling the group lost the per-skill preference")
			}
			if err := tt.Click(app.t("Search Skills")); err != nil {
				t.Fatal(err)
			}
			tt.Type("not-present")
			tt.Frame()
			if tt.HasText("External review skill") || !tt.HasText(app.t("No skills")) {
				t.Fatal("global skills did not respond to the shared search")
			}
		})
	}
}

func TestSkillDetailsAndEditorUseSeparateModalDialogs(t *testing.T) {
	app, core := runtimeSettingsTestApp(t)
	skill := contracts.UserSkill{ID: "review", Name: "Review change", Description: "Check changes before release.", Content: "# Review\nInspect the working tree.", Enabled: true}
	app.dispatch(contracts.Command{Kind: "resource.skill.save", Resource: &contracts.ResourceInput{Skill: &skill}})
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16), style.Gap(12)).Children(func() { app.skillSettings() })
	}, 1000, 800)
	add, ok := tt.Find("Add skill")
	if !ok {
		t.Fatal("missing add action")
	}
	if err := tt.Click("Skill details Review change"); err != nil {
		t.Fatal(err)
	}
	if app.capabilityUI.skillDialogSelection().Peek() != skillDialogDetails || app.capabilityUI.skillDialogSelection().Peek() == skillDialogEdit || !tt.HasText("Status") || !tt.HasText("SKILL.md") {
		t.Fatal("list did not open the read-only details dialog")
	}
	tt.ClickAt(ui.Point{X: add.X + add.W/2, Y: add.Y + add.H/2})
	if app.capabilityUI.skillDialogSelection().Peek() == skillDialogEdit {
		t.Fatal("details modal allowed an underlying add action")
	}
	if app.capabilityUI.skillDialogSelection().Peek() != skillDialogDetails {
		if err := tt.Click("Skill details Review change"); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(0, ui.KeyEscape)
	if app.capabilityUI.skillDialogSelection().Peek() == skillDialogDetails {
		t.Fatal("Escape did not dismiss the details dialog")
	}
	if err := tt.Click("Skill details Review change"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Edit skill"); err != nil {
		t.Fatal(err)
	}
	if app.capabilityUI.skillDialogSelection().Peek() != skillDialogEdit || app.capabilityUI.skillDialogSelection().Peek() == skillDialogDetails || tt.HasText("Import directory") {
		t.Fatal("editing reused the details or import form")
	}
	app.capabilityUI.skill.Content = "# Review\nRead and test every changed behavior."
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if app.capabilityUI.skillDialogSelection().Peek() == skillDialogEdit || snapshot.UserResources.Skills[0].Content != app.capabilityUI.skill.Content {
		t.Fatalf("skill edit did not persist through the real core: %s", app.errorText)
	}
}

func TestSkillImportDialogPreservesMetadataAndSupportFiles(t *testing.T) {
	t.Run("dark regular window", func(t *testing.T) { testSkillImportDialog(t, true, 1000) })
	t.Run("light narrow window", func(t *testing.T) { testSkillImportDialog(t, false, 440) })
}

func testSkillImportDialog(t *testing.T, dark bool, width int) {
	t.Helper()
	app, core := runtimeSettingsTestApp(t)
	app.palette = design.Palette("gcode", dark)
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "SKILL.md"), []byte("---\nname: local-review\ndescription: Imported review instructions\n---\n\nRead supporting examples."), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(directory, "examples"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "examples", "review.md"), []byte("Review the diff."), 0644); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16), style.Gap(12)).Children(func() { app.skillSettings() })
	}, float32(width), 800)
	if err := tt.Click("Import skill"); err != nil {
		t.Fatal(err)
	}
	_, importDialog := tt.AccessByRole(ui.RoleDialog, "Import skill")
	_, skillEditor := tt.AccessByRole(ui.RoleTextField, "SKILL.md")
	if app.capabilityUI.skillDialogSelection().Peek() != skillDialogImport || app.capabilityUI.skillDialogSelection().Peek() == skillDialogEdit || !importDialog || skillEditor {
		t.Fatal("import action did not open its own directory dialog")
	}
	app.selectSkillImportDirectory(directory)
	tt.Frame()
	draft := app.capabilityUI.skill
	if draft.Name != "local-review" || draft.Description != "Imported review instructions" {
		t.Fatalf("directory selection did not fill the import form: %+v", draft)
	}
	before, err := core.Snapshot(context.Background())
	if err != nil || len(before.UserResources.Skills) != 0 {
		t.Fatalf("preview saved a skill: %+v, %v", before.UserResources.Skills, err)
	}
	app.capabilityUI.skill.Name = "Renamed review"
	tt.Frame()
	if err := tt.Click("Import"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if app.errorText != "" || len(snapshot.UserResources.Skills) != 1 {
		t.Fatalf("directory import failed: %s", app.errorText)
	}
	got := snapshot.UserResources.Skills[0]
	if got.Name != "Renamed review" || got.Description != "Imported review instructions" || !slices.Contains(got.Files, "examples/review.md") {
		t.Fatalf("import lost skill metadata or support files: %+v", got)
	}
	if err := tt.Click("Skill details Renamed review"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("examples/review.md") || !tt.HasText("Imported review instructions") || got.Path == "" || !tt.HasText(got.Path) {
		t.Fatal("details omit imported description, host path or support files")
	}
}

type failingSkillSettingsService struct{ contracts.Service }

func (s failingSkillSettingsService) Execute(ctx context.Context, command contracts.Command) error {
	if command.Kind == "resource.skill.import" || command.Kind == "resource.skill.save" {
		return errors.New("skill storage unavailable")
	}
	return s.Service.Execute(ctx, command)
}

func TestSkillDialogSaveFailuresKeepTheCorrectDraft(t *testing.T) {
	for _, kind := range []string{"edit", "import"} {
		t.Run(kind, func(t *testing.T) {
			app, _ := runtimeSettingsTestApp(t)
			app.service = failingSkillSettingsService{app.service}
			action := "Save"
			if kind == "import" {
				app.importSkill()
				app.capabilityUI.skillImport = filepath.Join(t.TempDir(), "keep-directory")
				action = "Import"
			} else {
				app.editSkill(nil)
			}
			app.capabilityUI.skill.Name = "Keep my skill"
			app.capabilityUI.skill.Description = "Retain this unsaved description."
			tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.skillSettings() }, 1000, 800)
			if err := tt.Click(action); err != nil {
				t.Fatal(err)
			}
			if app.errorText == "" || app.capabilityUI.skill.Name != "Keep my skill" || app.capabilityUI.skill.Description != "Retain this unsaved description." {
				t.Fatal("failed save lost its draft or error")
			}
			if kind == "import" && (app.capabilityUI.skillDialogSelection().Peek() != skillDialogImport || app.capabilityUI.skillDialogSelection().Peek() == skillDialogEdit) {
				t.Fatal("failed import reopened the editor instead of import")
			}
			if kind == "edit" && app.capabilityUI.skillDialogSelection().Peek() != skillDialogEdit {
				t.Fatal("failed save did not reopen the editor")
			}
		})
	}
}

func TestSkillDialogsRenderBothLanguages(t *testing.T) {
	directory := os.Getenv("GCODE_SETTINGS_EVIDENCE")
	if directory == "" {
		t.Skip("set GCODE_SETTINGS_EVIDENCE to record rendered evidence")
	}
	for _, language := range []string{"en", "zh-CN"} {
		t.Run(language, func(t *testing.T) {
			app, _ := runtimeSettingsTestApp(t)
			app.state.Settings.General.Language = language
			app.route, app.section = "settings", "Skills"
			app.state.UserResources.Skills = []contracts.UserSkill{{ID: "review", Name: "Review change", Description: "Check changes before release.", Content: "# Review\nRead and test changed behavior.", Enabled: true, Path: `C:\Users\user\.gcode\skills\review\SKILL.md`, Files: []string{"examples/review.md", "scripts/check.ps1"}}}
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
					ui.Column().Style(style.Width(220), style.Height(style.Fill)).Children(func() { app.settingsNavigation() })
					app.settingsView()
				})
			}, 1100, 850)
			tt.SetLocale(language)
			for _, mode := range []string{"details", "edit", "import"} {
				switch mode {
				case "details":
					app.showSkillDetails(app.state.UserResources.Skills[0])
				case "edit":
					app.editSkill(&app.state.UserResources.Skills[0])
				case "import":
					app.importSkill()
					app.capabilityUI.skillImport = `D:\skills\release-review`
				}
				tt.Frame()
				if err := os.MkdirAll(directory, 0755); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(directory, "settings-skill-"+mode+"-"+language)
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
				data, _ := json.MarshalIndent(map[string]any{"renderer": "MyGo ui.NewTester; not native-window or visual parity acceptance", "language": language, "dialog": mode, "width": 1100, "height": 850}, "", "  ")
				if err := os.WriteFile(path+".json", append(data, '\n'), 0644); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
