package desktop

import (
	"testing"

	"gcode/internal/designsystem"
	"github.com/egoist/mygo/ui"
)

func holdDelete(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	tt.Advance(designsystem.DialogEnterDuration)
	button, ok := tt.AccessByRole(ui.RoleButton, label)
	if !ok {
		t.Fatalf("missing delete confirmation %q among %v", label, tt.Texts())
	}
	at := button.Bounds.Center()
	tt.Press(at, 0)
	tt.Advance(designsystem.DeleteHold)
	tt.Release(at)
	tt.Frame()
}
