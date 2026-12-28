package designsystem

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"gcode/internal/design"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestControlFeedbackKeepsTargetsAndStops(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, reduced := range []bool{false, true} {
			t.Run(fmt.Sprintf("dark=%v/reduced=%v", dark, reduced), func(t *testing.T) {
				p := design.Palette("", dark)
				clicks := 0
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(p.UI())
					if reduced {
						c.SetMotion(ui.MotionReduced)
					} else {
						c.SetMotion(ui.MotionFull)
					}
					ui.Row().Style(s.Padding(16)).Children(func() {
						Button("Save", ButtonPlain).Style(s.Width(100)).OnClick(func() { clicks++ })
					})
				}, 180, 90)
				t.Cleanup(tt.Close)
				box, ok := tt.Find("Save")
				if !ok {
					t.Fatal("action missing")
				}
				center := box.Center()
				color := func() uint32 {
					now, ok := tt.Find("Save")
					if !ok || now != box {
						t.Fatalf("hover moved button %v to %v", box, now)
					}
					pixel := tt.Image().RGBAAt(int(center.X), int(center.Y))
					return uint32(pixel.R)<<16 | uint32(pixel.G)<<8 | uint32(pixel.B)
				}
				base := color()
				tt.MoveTo(center)
				tt.Advance(24 * time.Millisecond)
				mid := color()
				tt.Advance(180 * time.Millisecond)
				hover := color()
				tt.Press(center, 0)
				tt.Advance(180 * time.Millisecond)
				press := color()
				if hover == base || press == hover || press == base || (mid == hover) != reduced || mid == base {
					t.Fatalf("base=%06x mid=%06x hover=%06x pressed=%06x", base, mid, hover, press)
				}
				tt.Release(center)
				tt.MoveTo(ui.Point{X: 154, Y: 64})
				tt.Advance(20 * time.Millisecond)
				tt.MoveTo(center)
				tt.Advance(20 * time.Millisecond)
				tt.MoveTo(ui.Point{X: 154, Y: 64})
				tt.Advance(230 * time.Millisecond)
				if color() != base || clicks != 1 {
					t.Fatal("reversing feedback changed the action or resting color")
				}
			})
		}
	}
}

func TestTabMarkMovesWithoutRelayout(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(fmt.Sprint(reduced), func(t *testing.T) {
			var index *ui.Signal[int]
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(design.Palette("gcode-light", false).UI())
				if reduced {
					c.SetMotion(ui.MotionReduced)
				} else {
					c.SetMotion(ui.MotionFull)
				}
				index = ui.NewSignal(0)
				UnderlineTabsSignal(index, []Tab{{"first", "Session"}, {"second", "Usage report"}, {"third", "Settings"}})
			}, 450, 72)
			t.Cleanup(tt.Close)
			tt.Advance(time.Second)
			left, ok := tt.Find("Session")
			right, ok2 := tt.Find("Settings")
			if !ok || !ok2 {
				t.Fatal("missing tab")
			}
			line := func() []byte {
				img := tt.Image()
				y := int(left.Y+left.H) - 1
				return bytes.Clone(img.Pix[img.PixOffset(0, y):img.PixOffset(img.Bounds().Dx(), y)])
			}
			start := line()
			index.Set(2)
			tt.Frame()
			tt.Advance(28 * time.Millisecond)
			mid := line()
			tt.Advance(220 * time.Millisecond)
			end := line()
			if bytes.Equal(start, end) || bytes.Equal(start, mid) || bytes.Equal(mid, end) != reduced {
				t.Fatalf("selection indicator did not follow motion preference, reduced=%v", reduced)
			}
			if now, _ := tt.Find("Session"); now != left {
				t.Fatalf("inactive target moved %v -> %v", left, now)
			}
			if now, _ := tt.Find("Settings"); now != right {
				t.Fatalf("active target moved %v -> %v", right, now)
			}
			if err := tt.Click("Session"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(220 * time.Millisecond)
			if index.Peek() != 0 || !bytes.Equal(line(), start) {
				t.Fatalf("click did not return to the first tab")
			}
		})
	}
}

func TestMessageFoldMaskClearsOnExpand(t *testing.T) {
	for _, height := range []float32{72, 180} {
		expanded := ui.NewSignal(false)
		tt := ui.NewTester(func() {
			ui.Column().Style(s.Background(s.Hex("#ffffff"))).Children(func() {
				body := ui.Column().Style(s.Width(120), s.Overflow(s.Clip)).Children(func() {
					ui.Box().Style(s.Width(120), s.Height(height), s.NoShrink(true), s.Background(s.Hex("#101010")))
				})
				FoldMessage(body, expanded)
			})
		}, 150, 200)
		t.Cleanup(tt.Close)
		tt.Frame()
		img := tt.Image()
		if height < 110 {
			if img.RGBAAt(20, int(height)-3).R > 32 {
				t.Fatal("short message was dimmed")
			}
			continue
		}
		if img.RGBAAt(20, 105).R < 110 || img.RGBAAt(20, 20).R > 32 {
			t.Fatal("folded edge did not fade")
		}
		for _, prefs := range []ui.Preferences{{HighContrast: true}, {ReduceTransparency: true}} {
			tt.SetPreferences(prefs)
			tt.Frame()
			img = tt.Image()
			if img.RGBAAt(20, 105).R > 32 || img.RGBAAt(20, 175).R < 220 {
				t.Fatal("accessibility preference must remove the fade but preserve folding")
			}
			tt.SetPreferences(ui.Preferences{})
			tt.Frame()
			if tt.Image().RGBAAt(20, 105).R < 110 {
				t.Fatal("fold fade did not return after restoring preferences")
			}
		}
		expanded.Set(true)
		tt.Frame()
		img = tt.Image()
		if img.RGBAAt(20, 105).R > 32 || img.RGBAAt(20, 175).R > 32 {
			t.Fatal("expanded message retained the fade")
		}
	}
}
