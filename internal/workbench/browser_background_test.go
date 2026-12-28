package workbench

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestBrowserPreviewMovesWithinWindow(t *testing.T) {
	var b browser
	visible := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		ui.DynamicOn(visible.Get, func(show bool) {
			if !show {
				return
			}
			panel := ui.Column().Style(style.Width(242), style.Height(190))
			panel.Children(func() {
				grip := ui.Box().Label("preview grip").Style(style.Width(style.Fill), style.Height(30))
				b.bindPreviewGrip(panel, grip)
			})
		})
	}, 960, 640)
	defer tt.Close()
	if r, ok := tt.Find("preview grip"); !ok || r.X != 702 || r.Y != 54 {
		t.Fatalf("preview grip must be on screen on its first frame: %+v", r)
	}
	check := func(x, y float32) ui.Point {
		t.Helper()
		tt.Frame()
		tt.Frame()
		got, ok := tt.Find("preview grip")
		if !ok || got.X != x || got.Y != y {
			t.Fatalf("preview grip = %+v (found %v), want (%g, %g)", got, ok, x, y)
		}
		return got.Center()
	}
	start := check(702, 54)
	tt.Drag(start, ui.Point{X: start.X - 120, Y: start.Y + 130})
	center := check(582, 184)
	tt.Drag(center, ui.Point{X: -100, Y: 900})
	check(16, 434)
	tt.Resize(400, 350)
	check(16, 144)
	visible.Set(false)
	tt.Frame()
	if _, ok := tt.Find("preview grip"); ok {
		t.Fatal("hidden grip visible")
	}
	visible.Set(true)
	reset := check(16, 144)
	tt.PressButton(reset, 0, 2)
	tt.Release(reset)
	check(142, 54)
	tt.Resize(242, 190)
	zero := check(0, 0)
	tt.Drag(zero, ui.Point{X: 20, Y: 120})
	tt.Resize(960, 640)
	check(702, 54)
}
