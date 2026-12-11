package designsystem

import (
	"testing"

	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func TestControlsWriteUserEditsToDraft(t *testing.T) {
	var checked, enabled, notified bool
	var text string
	tester := ui.NewTester(func() {
		ui.Column().Children(func() {
			Checkbox(&checked, "Show details")
			TextInput(&text).Label("Title")
			Switch(&enabled, "Enabled", false, func(value bool) {
				notified = value
			}, SwitchAppearance{Palette: design.Palette("gcode-light", false)})
		})
	}, 320, 220)

	if err := tester.Click("Show details"); err != nil {
		t.Fatal(err)
	}
	if !checked {
		t.Fatal("checkbox did not update the draft")
	}
	if err := tester.Focus("Title"); err != nil {
		t.Fatal(err)
	}
	tester.Type("New title")
	if text != "New title" {
		t.Fatalf("draft title = %q", text)
	}
	if err := tester.Click("Enabled"); err != nil {
		t.Fatal(err)
	}
	if !enabled || !notified {
		t.Fatalf("switch draft = %t, notification = %t", enabled, notified)
	}
}
