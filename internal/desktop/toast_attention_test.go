package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Attention capture: a toast may appear while the pointer and keyboard are
// somewhere else, and it must not take the focus or shift what the user is
// looking at.
func TestToastDoesNotTakeFocusOrMoveThePage(t *testing.T) {
	a, _ := settingsTestApp(t)
	tt := ui.NewTester(a.View, 900, 700)
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	focused := focusedAccess(tt)
	if focused == "" {
		t.Fatal("no control took the first Tab")
	}
	t.Logf("focused control: %q", focused)
	before, ok := tt.AccessNamed(focused)
	if !ok {
		t.Fatalf("focused control %q has no bounds", focused)
	}
	a.notification(toastError, "未能保存设置，请稍后重试。")
	tt.Frame()
	if after := focusedAccess(tt); after != focused {
		t.Fatalf("the toast moved the focus from %q to %q", focused, after)
	}
	after, ok := tt.AccessNamed(focused)
	if !ok || after.Bounds != before.Bounds {
		t.Fatalf("the control moved under the toast: %+v then %+v", before.Bounds, after.Bounds)
	}
	for _, info := range tt.AccessAll() {
		if info.Focused && info.Name == "未能保存设置，请稍后重试。" {
			t.Fatal("the toast took the focus")
		}
	}
	tt.Advance(toastLifetime)
	if tt.HasText("未能保存设置，请稍后重试。") || focusedAccess(tt) != focused {
		t.Fatal("the toast did not expire without moving focus")
	}
}

func focusedAccess(tt *ui.Tester) string {
	for _, info := range tt.AccessAll() {
		if info.Focused {
			return info.Name
		}
	}
	return ""
}
