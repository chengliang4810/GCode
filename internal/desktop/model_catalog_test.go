package desktop

import (
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestDeviceMenuRestoresFocusAndHonorsControlledClose(t *testing.T) {
	a := testApp(t)
	a.state.Devices = append(a.state.Devices, contracts.Device{ID: "remote", Name: "Remote host"})
	tt := ui.NewTester(a.devicePicker, 1320, 880)
	if err := tt.Click("Select device"); err != nil {
		t.Fatal(err)
	}
	if !a.deviceMenuSignal().Peek() || !tt.HasText("Remote host") {
		t.Fatal("device choices did not open")
	}
	tt.Key(0, ui.KeyEscape)
	if a.deviceMenuSignal().Peek() || !tt.Focused("Select device") {
		t.Fatal("Escape did not close the menu and return focus to its trigger")
	}
	a.deviceMenuSignal().Set(true)
	tt.Frame()
	if !tt.HasText("Remote host") {
		t.Fatal("application-controlled menu opening was ignored")
	}
	a.deviceMenuSignal().Set(false)
	tt.Frame()
	if tt.HasText("Remote host") {
		t.Fatal("application-controlled menu closing left stale device choices")
	}
}
