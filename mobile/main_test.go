package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPhoneWindowBackgroundFollowsAppearanceUnderSystemBars(t *testing.T) {
	a := newApp()
	theme := ui.LightTheme()
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(theme)
		a.windowView()
	}, 360, 800)
	tt.SetInsets(38, 0, 44, 0)
	for _, current := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
		theme = current
		tt.Frame()
		want := phonePalette(current).page
		for _, y := range []float32{12, 400, 784} {
			if got := pixel(tt, 8, y); got != want {
				t.Errorf("dark=%v, y=%g background=%v, want %v", current.Dark, y, got, want)
			}
		}
	}
}
