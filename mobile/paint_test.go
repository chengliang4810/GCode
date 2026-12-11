package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The palette reaches the pixels: a token file that says #F5F5F5 proves
// nothing if the frame still paints the window's white (resume.md §2.1 — the
// token layer stood unconnected for a day and not one pixel moved).
func TestTheScreenSitsOnTheReferenceGray(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := twoConversations()
		a.screen = screenSessions
		theme := ui.LightTheme()
		if dark {
			theme = ui.DarkTheme()
		}
		// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		k := phoneTokens()
		tt := ui.NewTester(func() { a.view() }, 360, 800)
		tt.SetDark(dark)
		tt.Frame()

		// The page's own margin, on both sides of the list and above the
		// bottom bar, is the reference's gray.
		for _, p := range [][2]float32{{1, 300}, {359, 300}, {1, 780}} {
			if got := at(tt, 360, p[0], p[1]); got != k.Page {
				t.Errorf("dark=%v: the page at (%g,%g) is %v, the reference's gray is %v", dark, p[0], p[1], got, k.Page)
			}
		}
		if k.Page == theme.Background {
			t.Fatalf("dark=%v: the page's gray is the window's own background: the screen would paint nothing of its own", dark)
		}

		// And it is the page most of the screen stands on, not a stripe of it.
		img := tt.Image()
		var page, all int
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				c := img.RGBAAt(x, y)
				all++
				if c.R == k.Page.R && c.G == k.Page.G && c.B == k.Page.B {
					page++
				}
			}
		}
		if share := float64(page) / float64(all); share < 0.4 {
			t.Errorf("dark=%v: the page's gray covers %.0f%% of the screen, want at least 40%%: the list and the bars are painting over it", dark, share*100)
		}
	}
}
