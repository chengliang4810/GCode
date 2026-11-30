package ui

import "testing"

func TestHandleScrolledBoundsIncludesUncommittedAncestorScroll(t *testing.T) {
	var scroll ScrollState
	var child Handle
	var predicted Rect
	tt := NewTester(func(c *Context) {
		Scroll(c).Fill().TrackScroll(&scroll).Children(func() {
			Box(c).Height(10000).Shrink(0).Bind(&child)
			predicted = child.ScrolledBounds(c)
		})
	}, 200, 200)
	tt.Frame()
	if predicted.Y != 0 || predicted.H != 10000 {
		t.Fatalf("initial bounds %+v", predicted)
	}
	tt.Scroll(100, 100, 0, 600)
	if predicted.Y != -600 {
		t.Fatalf("build used old scroll geometry: %+v", predicted)
	}
	scroll.Y = 4000
	tt.Frame()
	if predicted.Y != -4000 {
		t.Fatalf("programmatic jump used old scroll geometry: %+v", predicted)
	}
}

func TestHandleScrolledBoundsNestedScrollZoomAndPendingListJump(t *testing.T) {
	var outer, inner ScrollState
	var child Handle
	var predicted Rect
	tt := NewTester(func(c *Context) {
		Scroll(c).Fill().TrackScroll(&outer).Children(func() {
			Box(c).Height(100).Shrink(0)
			Scroll(c).Height(400).Shrink(0).TrackScroll(&inner).Children(func() {
				Box(c).Height(10000).Shrink(0).Bind(&child)
				predicted = child.ScrolledBounds(c)
			})
			Box(c).Height(1000).Shrink(0)
		})
	}, 300, 300)
	outer.Y = 80
	inner.Y = 1000
	tt.Frame()
	if predicted.Y != -980 {
		t.Fatalf("nested offsets not combined: %+v", predicted)
	}
	tt.SetZoom(2)
	outer.Y = 100
	inner.Y = 2000
	tt.Frame()
	if predicted.Y != -2000 {
		t.Fatalf("zoomed content coordinates wrong: %+v", predicted)
	}
	var list ListState
	var table Handle
	unknown := false
	lt := NewTester(func(c *Context) {
		List(c, &list, 1, func(int) {
			Box(c).Height(10000).Shrink(0).Bind(&table)
			if table.ScrolledBounds(c).H == 0 {
				unknown = true
			}
		}).Fill()
	}, 300, 300)
	unknown = false
	list.ScrollToEnd()
	lt.Frame()
	if !unknown {
		t.Fatal("pending row request exposed stale geometry")
	}
}
