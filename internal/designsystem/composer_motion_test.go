package designsystem

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestComposerGlyphKeepsHitTarget(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		count := 0
		tt := ui.NewTester(func() {
			ui.Current().SetMotion(ui.MotionFull)
			ui.ButtonBase().Group().Label("Send").Style(s.Width(32), s.Height(32), s.Align(s.Center), s.Justify(s.Center)).
				OnClick(func() { count++ }).Children(func() {
				ComposerActionGlyph(reduced, func() {
					ui.Box().Style(s.Width(16), s.Height(16), s.Background(s.Hex("#FF0000")))
				})
			})
		}, 64, 64)
		button, ok := tt.Find("Send")
		if !ok {
			t.Fatal("missing button")
		}
		pixels := func() int {
			image := tt.Image()
			n := 0
			for y := range image.Bounds().Dy() {
				for x := range image.Bounds().Dx() {
					r, g, b, _ := image.At(x, y).RGBA()
					if r > 0xcc00 && g < 0x3300 && b < 0x3300 {
						n++
					}
				}
			}
			return n
		}
		initial := pixels()
		point := button.Center()
		tt.Press(point, 0)
		tt.Advance(140 * time.Millisecond)
		pressed := pixels()
		if now, _ := tt.Find("Send"); now != button || initial == 0 || (initial == pressed) != reduced {
			t.Fatalf("reduced=%v, button %v -> %v, glyph %d -> %d", reduced, button, now, initial, pressed)
		}
		tt.Release(point)
		tt.Advance(140 * time.Millisecond)
		if count != 1 || pixels() != initial {
			t.Fatalf("clicks=%d glyph did not return to rest", count)
		}
	}
}
