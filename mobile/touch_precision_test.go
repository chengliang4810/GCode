package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Touch tolerance: a thumb landing a DIP or two inside a neighbour's edge
// still hits the control it aimed at, and a press that wanders off the control
// before release does not count as a tap.
func TestAdjacentButtonsTakeTheNearerEdgeAndIgnoreAPullAway(t *testing.T) {
	a := newApp()
	a.language = "en"
	left, right := 0, 0
	tt := ui.NewTester(func(c *ui.Context) {
		k := phoneTokens(c.Theme())
		ui.Row(c).Gap(0).Children(func() {
			actionButton(c.Key("left"), k, actionOptions{Label: "Left", OnClick: func() { left++ }})
			actionButton(c.Key("right"), k, actionOptions{Label: "Right", OnClick: func() { right++ }})
		})
	}, 360, 200)
	tt.Frame()
	l, okL := tt.Access("Left")
	r, okR := tt.Access("Right")
	if !okL || !okR {
		t.Fatalf("buttons missing: %v", tt.Texts())
	}
	l.Bounds, r.Bounds = l.Bounds, r.Bounds
	if l.Bounds.X+l.Bounds.W != r.Bounds.X {
		t.Fatalf("buttons are not adjacent: left=%+v right=%+v", l.Bounds, r.Bounds)
	}
	// Two DIP inside the left button's right edge.
	tt.ClickAt(l.Bounds.X+l.Bounds.W-2, l.Bounds.Y+l.Bounds.H/2)
	tt.Frame()
	if left != 1 || right != 0 {
		t.Fatalf("a tap inside the left edge hit left=%d right=%d", left, right)
	}
	// Two DIP inside the right button's left edge.
	tt.ClickAt(r.Bounds.X+2, r.Bounds.Y+r.Bounds.H/2)
	tt.Frame()
	if left != 1 || right != 1 {
		t.Fatalf("a tap inside the right edge hit left=%d right=%d", left, right)
	}
	// Press on the left button, wander 80 DIP away, release there.
	tt.Press(l.Bounds.X+l.Bounds.W/2, l.Bounds.Y+l.Bounds.H/2)
	tt.Move(l.Bounds.X+l.Bounds.W/2+80, l.Bounds.Y+l.Bounds.H/2+40)
	tt.Release(l.Bounds.X+l.Bounds.W/2+80, l.Bounds.Y+l.Bounds.H/2+40)
	tt.Frame()
	if left != 1 {
		t.Fatalf("a press that left the button still fired it: %d taps", left)
	}
}
