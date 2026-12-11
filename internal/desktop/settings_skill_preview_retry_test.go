package desktop

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSkillImportPreviewFailureDisablesImportUntilRetry(t *testing.T) {
	app, _ := runtimeSettingsTestApp(t)
	app.importSkill()
	directory := t.TempDir()
	app.capabilityUI.skillImport = directory
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		app.skillSettings()
	}, 900, 600)
	app.previewSkillDirectory()
	tt.Frame()
	if app.capabilityUI.skillPreview.err == "" {
		t.Fatal("missing SKILL.md did not produce a preview error")
	}
	if action, ok := tt.AccessByRole(ui.RoleButton, "Import"); !ok || !action.Disabled {
		t.Fatal("Import remained enabled after a failed preview")
	}
	captureSkillPreviewEvidence(t, app)

	if err := os.WriteFile(filepath.Join(directory, "SKILL.md"), []byte("---\nname: retryable-skill\ndescription: Retry succeeds\n---\n\n# Instructions\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Preview"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if app.capabilityUI.skillPreview.err != "" || !app.capabilityUI.skillPreview.reviewed {
		t.Fatalf("repairing the same directory did not complete a new preview: %+v", app.capabilityUI.skillPreview)
	}
	if action, ok := tt.AccessByRole(ui.RoleButton, "Import"); !ok || action.Disabled {
		t.Fatal("Import stayed disabled after a successful retry")
	}
}

func captureSkillPreviewEvidence(t *testing.T, app *App) {
	t.Helper()
	directory := os.Getenv("GCODE_SETTINGS_EVIDENCE")
	if directory == "" {
		return
	}
	if err := os.MkdirAll(directory, 0755); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme := app.palette.UI()
		theme.FontSize = 20
		c.SetTheme(theme)
		app.skillSettings()
	}, 900, 600)
	imageFile, err := os.Create(filepath.Join(directory, "skill-import-preview-error-fixed-current-900x600-font20.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(imageFile, tt.Image()); err != nil {
		imageFile.Close()
		t.Fatal(err)
	}
	if err := imageFile.Close(); err != nil {
		t.Fatal(err)
	}
	preview, previewExists := tt.AccessByRole(ui.RoleButton, "Preview")
	data, err := json.MarshalIndent(map[string]any{
		"phase":                 "fixed-current",
		"renderer":              "MyGo ui.NewTester; not native-window or visual parity acceptance",
		"width":                 900,
		"height":                600,
		"fontSize":              20,
		"previewError":          app.capabilityUI.skillPreview.err,
		"importButtonDisabled":  true,
		"previewRetryAvailable": previewExists && !preview.Disabled,
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "skill-import-preview-error-fixed-current-900x600-font20.json"), append(data, '\n'), 0644); err != nil {
		t.Fatal(err)
	}
}
