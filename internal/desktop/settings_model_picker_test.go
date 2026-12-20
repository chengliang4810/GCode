package desktop

import (
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestSettingsModelPickerNaming(t *testing.T) {
	app, backend := settingsTestApp(t)
	app.state.Providers = []contracts.Provider{{ID: "a", Name: "Provider A", Enabled: true}, {ID: "b", Name: "Provider B", Enabled: true}}
	app.state.Models = []contracts.Model{{ID: "a/one", ProviderID: "a", Label: "One"}, {ID: "b/two", ProviderID: "b", Label: "Two"}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		app.generalSettings()
	}, 650, 1100)
	for _, label := range []string{"Thread naming model", "Provider B", "Thread naming model b/two"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := backend.Snapshot(t.Context())
	if err != nil || snapshot.Settings.General.ThreadNamingModel != "b/two" {
		t.Fatalf("naming model was not saved: %v", err)
	}
}
