package desktop

import (
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestAutomationUndoPersistsVisibleFields(t *testing.T) {
	app, core := settingsTestApp(t)
	desktopExecute(t, core, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: model.Provider{ID: "schedule", Name: "Test", Protocol: model.Chat, BaseURL: "http://127.0.0.1:1", Models: []model.Model{{ID: "model"}}}}})
	app.apply(desktopSnapshot(t, core))
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(app.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8)).Children(func() { app.automationPage(func() float32 { return 900 }) })
	}, 900, 1400)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("New automation")
	app.automationUI.Draft.Name = "Before"
	app.automationUI.Draft.Prompt = "Check files"
	click("Save")
	click("Edit")
	for _, label := range []string{"Automation name", "Automation prompt"} {
		field, ok := tt.AccessByRole(ui.RoleTextField, label)
		if !ok {
			t.Fatalf("missing field %s", label)
		}
		tt.ClickAt(field.Bounds.Center())
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type("After")
		tt.Frame()
		if app.automationUI.Draft.Name != "After" && app.automationUI.Draft.Prompt != "After" {
			t.Fatalf("did not edit %s", label)
		}
		tt.Key(ui.Cmd, ui.KeyZ)
		tt.Frame()
	}
	click("Save")
	state := desktopSnapshot(t, core)
	if len(state.Automations) != 1 || state.Automations[0].Name != "Before" || state.Automations[0].Prompt != "Check files" || app.automationUI.Error != "" {
		t.Fatalf("undo was not persisted: %+v %s", state.Automations, app.automationUI.Error)
	}
}
