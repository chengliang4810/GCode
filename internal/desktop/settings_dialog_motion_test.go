package desktop

import (
	"bytes"
	"testing"
	"time"

	"gcode/internal/designsystem"
	"github.com/egoist/mygo/ui"
)

func TestSettingsDialogEnterMotion(t *testing.T) {
	for _, preference := range []string{"off", "on"} {
		t.Run(preference, func(t *testing.T) {
			a := testApp(t)
			a.state.Settings.Appearance.MotionPreference = preference
			open := ui.NewSignal(false)
			tt := ui.NewTester(func() {
				a.configureMotion()
				a.drawSettingsDialogSignal("entry-test", "Edit command", open, 400, func() {
					ui.Text("Command name")
				}, nil)
			}, 640, 480)
			for range 2 {
				open.Set(true)
				tt.Frame()
				first := bytes.Clone(tt.Image().Pix)
				tt.Advance(designsystem.DialogEnterDuration + time.Second/30)
				moved := !bytes.Equal(first, tt.Image().Pix)
				if moved != (preference == "off") {
					t.Fatalf("dialog animated = %v with Reduce motion %q", moved, preference)
				}
				if err := tt.Click("Close dialog"); err != nil {
					t.Fatal(err)
				}
				if open.Peek() {
					t.Fatal("close did not dismiss the dialog")
				}
			}
		})
	}
}
