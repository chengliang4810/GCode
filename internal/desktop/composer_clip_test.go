package desktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestComposerLongDraftPaintClipped(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []float32{380, 736} {
			for _, hero := range []bool{false, true} {
				t.Run(fmt.Sprintf("dark=%v/width=%g/hero=%v", dark, width, hero), func(t *testing.T) {
					a := testApp(t, "default")
					a.palette = design.Palette("gcode", dark)
					a.draft = strings.Repeat("中文 internal/engine/files.go long wrapped paragraph ", 200)
					tt := ui.NewTester(func() {
						c := ui.Current()
						c.SetTheme(a.palette.UI())
						// TODO(mygo 1.0): .Background(a.palette.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						c.Root().Style(s.Background(a.palette.Background))
						// TODO(mygo 1.0): .Width(width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Column().Style(s.Position(s.Absolute), s.Left(30), s.Top(80), s.Width(width)).Children(func() {
							a.nativeComposerSurface(composerSurfaceProps{
								draft: &a.draft, input: &a.composer, surface: &a.composerSurface,
								controls: a.centralControls(), hero: func() bool { return hero }, widthHint: width,
								inputLabel: "Draft", attachLabel: "Attach", sendLabel: "Send",
								onSend: func(string) bool { return false }, onChooseAttach: func() {},
							})
						})
					}, float32(int(width)+60), 500)
					tt.Advance(time.Second)
					tt.Frame()
					input := a.composer.bounds
					if input.H != 260 {
						t.Fatalf("long draft did not reach viewport cap: %v", input)
					}
					content := tt.Image()
					captureWorkbenchAudit(t, tt, fmt.Sprintf("composer-clip-%v-%g-%v", dark, width, hero))
					// Keep the same capped geometry and controls, with no visible
					// glyphs. Every pixel outside the editor must remain identical.
					a.draft = strings.Repeat(" \n", 100)
					a.syncPrompt(&a.composerControls.prompt, a.draft)
					for range 4 {
						tt.Frame()
					}
					if a.composer.bounds != input {
						t.Fatalf("blank draft changed editor bounds: %v -> %v", input, a.composer.bounds)
					}
					blank := tt.Image()
					changedInside := false
					for y := 0; y < content.Bounds().Dy(); y++ {
						for x := 0; x < content.Bounds().Dx(); x++ {
							if float32(x) >= input.X && float32(x) < input.X+input.W &&
								float32(y) >= input.Y && float32(y) < input.Y+input.H {
								changedInside = changedInside || content.RGBAAt(x, y) != blank.RGBAAt(x, y)
								continue
							}
							if content.RGBAAt(x, y) != blank.RGBAAt(x, y) {
								t.Fatalf("draft painted outside editor %v at (%d, %d)", input, x, y)
							}
						}
					}
					if !changedInside {
						t.Fatal("clearing the visible glyphs did not change any pixels in the editor")
					}
				})
			}
		}
	}
}
