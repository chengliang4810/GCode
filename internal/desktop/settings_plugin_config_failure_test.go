package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type pluginConfigFailureService struct {
	contracts.Service
}

func (s pluginConfigFailureService) Execute(ctx context.Context, command contracts.Command) error {
	if command.Kind == "plugins.configure" {
		return errors.New("plugin configuration is invalid")
	}
	return s.Service.Execute(ctx, command)
}

func TestPluginConfigurationFailureKeepsMaskedDraftAndInlineError(t *testing.T) {
	app, _ := pluginUIFixture(t)
	app.service = pluginConfigFailureService{Service: app.service}
	tt := pluginUITester(app)
	id := app.state.Plugins.Installed[0].ID
	if err := tt.Click("Configure " + id); err != nil {
		t.Fatal(err)
	}
	*app.capabilityUI.plugins.config["token"] = "retry-secret"
	tt.Frame()
	if err := tt.Click("Save plugin configuration"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if app.errorText != "" {
		t.Fatalf("plugin form failure leaked into the global error overlay: %q", app.errorText)
	}
	if app.capabilityUI.plugins.configID != id || app.capabilityUI.plugins.config == nil ||
		*app.capabilityUI.plugins.config["token"] != "retry-secret" {
		t.Fatal("failed plugin configuration discarded the masked draft")
	}
	if alert, ok := tt.AccessByRole(ui.RoleAlert, "plugin configuration is invalid"); !ok || alert.Bounds.H <= 0 {
		t.Fatalf("inline plugin error is not visible: %+v", alert)
	}
	if save, ok := tt.AccessByRole(ui.RoleButton, "Save plugin configuration"); !ok || save.Disabled {
		t.Fatal("failed plugin form did not become retryable")
	}
	if tt.HasText("retry-secret") {
		t.Fatal("secret draft was rendered as public text")
	}
	capturePluginConfigurationEvidence(t, app)
}

func capturePluginConfigurationEvidence(t *testing.T, app *App) {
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
		app.settingsView()
	}, 900, 600)
	imageFile, err := os.Create(filepath.Join(directory, "plugin-config-failure-fixed-current-900x600-font20.png"))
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
	draftPreserved := app.capabilityUI.plugins.config != nil && app.capabilityUI.plugins.config["token"] != nil &&
		*app.capabilityUI.plugins.config["token"] == "retry-secret"
	data, err := json.MarshalIndent(map[string]any{
		"phase":            "fixed-current",
		"renderer":         "MyGo ui.NewTester; not native-window or visual parity acceptance",
		"width":            900,
		"height":           600,
		"fontSize":         20,
		"configOpen":       app.capabilityUI.plugins.configID != "",
		"draftPreserved":   draftPreserved,
		"globalError":      app.errorText,
		"inlineError":      app.capabilityUI.plugins.configError,
		"saveRetryEnabled": true,
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "plugin-config-failure-fixed-current-900x600-font20.json"), append(data, '\n'), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestPluginConfigurationLateFailureCannotOverwriteNewForm(t *testing.T) {
	app, _ := pluginUIFixture(t)
	second := contracts.InstalledPlugin{
		ID: "second@official", CatalogID: "second@official", Name: "second", Marketplace: "official", Enabled: true,
		Config: []contracts.PluginConfigField{{Key: "token", Title: "Second token", Type: "string", Sensitive: true}},
	}
	app.state.Plugins.Installed = append(app.state.Plugins.Installed, second)
	app.win = &mygo.Window{}
	t.Cleanup(func() { app.win = nil })
	tt := pluginUITester(app)
	firstID := app.state.Plugins.Installed[0].ID
	if err := tt.Click("Configure " + firstID); err != nil {
		t.Fatal(err)
	}
	*app.capabilityUI.plugins.config["token"] = "first-secret"
	tt.Frame()
	if err := tt.Click("Save plugin configuration"); err != nil {
		t.Fatal(err)
	}
	first := <-app.jobs
	if first.Command.RequestID == "" {
		t.Fatal("plugin configuration did not carry a completion ID")
	}
	tt.Frame()
	if save, ok := tt.AccessByRole(ui.RoleButton, "Save plugin configuration"); !ok || !save.Disabled {
		t.Fatal("submitted plugin form fields were not locked")
	}
	if closeAction, ok := tt.AccessByRole(ui.RoleButton, "Close"); !ok || closeAction.Disabled {
		t.Fatal("pending plugin form cannot be closed")
	}

	if err := tt.Click("Configure " + second.ID); err != nil {
		t.Fatal(err)
	}
	*app.capabilityUI.plugins.config["token"] = "second-secret"
	tt.Frame()
	app.finishDispatchedCommand(first, errors.New("late plugin failure"))
	tt.Frame()
	if app.errorText != "" || app.capabilityUI.plugins.configError != "" {
		t.Fatalf("late plugin failure surfaced after the form changed: global=%q inline=%q", app.errorText, app.capabilityUI.plugins.configError)
	}
	if app.capabilityUI.plugins.configID != second.ID || app.capabilityUI.plugins.config == nil ||
		*app.capabilityUI.plugins.config["token"] != "second-secret" {
		t.Fatal("late plugin failure overwrote the newer plugin draft")
	}
}
