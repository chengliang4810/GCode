package design

import (
	"math"
	"testing"

	"github.com/egoist/mygo/style"
)

// Salience: a destructive action must not read as the accent that marks the
// primary one. Hue alone does not separate them in every theme — some themes
// keep a warm accent and a warm danger — so the whole color does: the two stay
// apart by a visible lab distance, and the destructive control says what it
// does in words and an icon as well.
func TestDangerStaysVisiblyApartFromAccent(t *testing.T) {
	for _, variant := range Themes() {
		palette := Palette(variant.ID, variant.Appearance == "dark")
		if got := colorDistance(palette.Danger, palette.Accent); got < 25 {
			t.Errorf("%s danger against accent: ΔE %g, want at least 25", variant.ID, got)
		}
		if got := colorDistance(palette.Danger, palette.Success); got < 25 {
			t.Errorf("%s danger against success: ΔE %g, want at least 25", variant.ID, got)
		}
	}
}

// colorDistance is CIE76 on the two colors' lab coordinates: how far apart
// they look, where a difference of about 2 starts to show.
func colorDistance(a, b style.Color) float64 {
	l1, a1, b1 := lab(a)
	l2, a2, b2 := lab(b)
	return math.Sqrt((l1-l2)*(l1-l2) + (a1-a2)*(a1-a2) + (b1-b2)*(b1-b2))
}

func lab(c style.Color) (float64, float64, float64) {
	linear := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	r, g, b := linear(c.R), linear(c.G), linear(c.B)
	x := (0.4124*r + 0.3576*g + 0.1805*b) / 0.95047
	y := 0.2126*r + 0.7152*g + 0.0722*b
	z := (0.0193*r + 0.1192*g + 0.9505*b) / 1.08883
	f := func(t float64) float64 {
		if t > 0.008856 {
			return math.Cbrt(t)
		}
		return 7.787*t + 16.0/116
	}
	fx, fy, fz := f(x), f(y), f(z)
	return 116*fy - 16, 500 * (fx - fy), 200 * (fy - fz)
}
