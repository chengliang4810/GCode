package main

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Touch tolerance: a thumb landing a DIP or two inside a neighbour's edge
// still hits the control it aimed at, and a press that wanders off the control
// before release does not count as a tap.
func TestAdjacentButtonsTakeTheNearerEdgeAndIgnoreAPullAway(t *testing.T) {
	a := newApp()
	a.language = "en"
	left, right := 0, 0
	tt := ui.NewTester(func() {
		k := phoneTokens(ui.Current().Theme())
		ui.Row().Style(s.Gap(0)).Children(func() {
			// TODO(mygo 1.0): actionButton no longer takes a context: give the key to the element it makes with .Key
			actionButton(k, actionOptions{Label: "Left", OnClick: func() { left++ }})
			// TODO(mygo 1.0): actionButton no longer takes a context: give the key to the element it makes with .Key
			actionButton(k, actionOptions{Label: "Right", OnClick: func() { right++ }})
		})
	}, 360, 200)
	tt.Frame()
	l, okL := tt.AccessNamed("Left")
	r, okR := tt.AccessNamed("Right")
	if !okL || !okR {
		t.Fatalf("buttons missing: %v", tt.Texts())
	}
	if l.Bounds.X+l.Bounds.W != r.Bounds.X {
		t.Fatalf("buttons are not adjacent: left=%+v right=%+v", l.Bounds, r.Bounds)
	}
	// Two DIP inside the left button's right edge.
	tt.ClickAt(ui.Point{X: l.Bounds.X + l.Bounds.W - 2, Y: l.Bounds.Y + l.Bounds.H/2})
	tt.Frame()
	if left != 1 || right != 0 {
		t.Fatalf("a tap inside the left edge hit left=%d right=%d", left, right)
	}
	// Two DIP inside the right button's left edge.
	tt.ClickAt(ui.Point{X: r.Bounds.X + 2, Y: r.Bounds.Y + r.Bounds.H/2})
	tt.Frame()
	if left != 1 || right != 1 {
		t.Fatalf("a tap inside the right edge hit left=%d right=%d", left, right)
	}
	// Press on the left button, wander 80 DIP away, release there.
	tt.Press(ui.Point{X: l.Bounds.X + l.Bounds.W/2, Y: l.Bounds.Y + l.Bounds.H/2}, 0)
	tt.MoveTo(ui.Point{X: l.Bounds.X + l.Bounds.W/2 + 80, Y: l.Bounds.Y + l.Bounds.H/2 + 40})
	tt.Release(ui.Point{X: l.Bounds.X + l.Bounds.W/2 + 80, Y: l.Bounds.Y + l.Bounds.H/2 + 40})
	tt.Frame()
	if left != 1 {
		t.Fatalf("a press that left the button still fired it: %d taps", left)
	}
}
