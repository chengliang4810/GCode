package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Steering: a drag along the sidebar seam keeps the seam under the pointer
// while the hand wanders vertically, so the narrow path costs no width drift.
func TestSidebarDragSteersThroughVerticalWander(t *testing.T) {
	a := testApp(t, "default")
	tt := ui.NewTester(a.View, 1320, 880)
	divider, ok := tt.Find("Divider")
	if !ok {
		t.Fatal("sidebar divider missing")
	}
	start := a.sidebarWidth
	handle := divider.Center()
	tt.Press(ui.Point{X: handle.X, Y: handle.Y}, 0)
	for i := 1; i <= 6; i++ {
		x := handle.X + float32(i*20)
		y := handle.Y + float32(i*30)
		if i%2 == 1 {
			y = handle.Y - float32(i*20)
		}
		tt.MoveTo(ui.Point{X: x, Y: y})
		if want := start + float32(i*20); a.sidebarWidth < want-1 || a.sidebarWidth > want+1 {
			t.Fatalf("step %d: seam at %g, pointer asked for %g", i, a.sidebarWidth, want)
		}
	}
	tt.Release(ui.Point{X: handle.X + 40, Y: handle.Y + 120})
}
