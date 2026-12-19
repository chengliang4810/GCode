package desktop

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestDevicesRename(t *testing.T) {
	a, core := settingsTestApp(t)
	a.OpenRoute("settings/Devices")
	tt := ui.NewTester(a.View, 1320, 1000)
	if err := tt.Click("Rename"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Device name"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Studio")
	tt.Key(0, ui.KeyEnter)
	if a.integrationUI.RenameOpen || a.state.Devices[0].Name != "Studio" || !tt.HasText("Studio") {
		t.Fatal("rename did not save/close dialog")
	}
	if got := desktopSnapshot(t, core).Devices[0].Name; got != "Studio" {
		t.Fatalf("device rename was not persisted: %q", got)
	}
}
