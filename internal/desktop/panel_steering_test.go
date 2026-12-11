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
	tt.Press(ui.Point{X: divider.X, Y: 200}, 0)
	for i := 1; i <= 6; i++ {
		x := divider.X + float32(i*20)
		y := float32(200 + i*30)
		if i%2 == 1 {
			y = float32(200 - i*20)
		}
		tt.MoveTo(ui.Point{X: x, Y: y})
		if want := start + float32(i*20); a.sidebarWidth < want-1 || a.sidebarWidth > want+1 {
			t.Fatalf("step %d: seam at %g, pointer asked for %g", i, a.sidebarWidth, want)
		}
	}
	tt.Release(ui.Point{X: divider.X + 40, Y: 620})
}
