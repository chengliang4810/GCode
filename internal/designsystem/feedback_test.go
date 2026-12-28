package designsystem

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"gcode/internal/assets"
	"gcode/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestCounterRollsOnlyWithinOneUnit(t *testing.T) {
	type example struct {
		from, to      string
		roll, reduced bool
	}
	tests := []example{
		{"9", "10", true, false},
		{"12", "11", true, false},
		{"10 / 200", "9 / 200", true, false},
		{"999", "1k", false, false},
		{"8", "9", false, true},
	}
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		for _, seconds := range []int64{23, 60, 3600, 86400} {
			from, to := i18n.Duration(lang, (seconds-1)*1000), i18n.Duration(lang, seconds*1000)
			tests = append(tests, example{from, to, seconds == 23, false})
		}
	}
	for _, test := range tests {
		t.Run(test.from+"-to-"+test.to, func(t *testing.T) {
			paint := func(counter bool) []byte {
				t.Helper()
				value := ui.NewSignal(test.from)
				tt := ui.NewTester(func() {
					if test.reduced {
						ui.Current().SetMotion(ui.MotionReduced)
					} else {
						ui.Current().SetMotion(ui.MotionFull)
					}
					ui.Row().Style(s.Width(280), s.Height(55), s.Padding(12),
						s.TextColor(s.RGB(0, 0, 0)), s.Background(s.RGB(255, 255, 255))).Children(func() {
						if counter {
							Counter(value.Get)
							return
						}
						ref := ui.Text(value.Get).Style(s.FontFeatures("tnum"))
						if !test.reduced {
							ref.ContentTransition(ui.ContentTransition{Numeric: test.roll, Animation: ui.Animation{Duration: 175 * time.Millisecond, Ease: easeOut}})
						}
					})
				}, 280, 55)
				defer tt.Close()
				tt.Advance(time.Second)
				value.Set(test.to)
				tt.Frame()
				tt.Advance(42 * time.Millisecond)
				if !tt.HasExactText(test.to) || tt.HasExactText(test.from) {
					t.Fatal("more than one reading or stale text")
				}
				mid := tt.Image()
				tt.Advance(220 * time.Millisecond)
				if bytes.Equal(mid.Pix, tt.Image().Pix) != test.reduced {
					t.Fatal("counter did not follow the motion preference")
				}
				return mid.Pix
			}
			if !bytes.Equal(paint(true), paint(false)) {
				t.Fatalf("unexpected digit motion for %q -> %q, roll=%v", test.from, test.to, test.roll)
			}
		})
	}
}

func TestPopupOpensAtTrigger(t *testing.T) {
	for _, above := range []bool{false, true} {
		t.Run(fmt.Sprint(above), func(t *testing.T) {
			show := ui.NewSignal(false)
			tt := ui.NewTester(func() {
				ui.Current().SetMotion(ui.MotionFull)
				ui.Box().Style(s.Width(250), s.Height(260), s.Background(s.RGB(255, 255, 255))).Children(func() {
					at := float32(42)
					if above {
						at = 218
					}
					anchor := ui.Box().Style(s.Position(s.Absolute), s.Left(50), s.Top(at), s.Width(40), s.Height(22))
					ui.Show(show.Get, func() {
						panel := ui.Box().Label("Popup").Style(s.Position(s.Absolute), s.Left(50), s.Top(80), s.Width(165), s.Height(120), s.Background(s.RGB(0, 0, 0)))
						PopupMotion(panel, anchor)
					})
				})
			}, 250, 260)
			t.Cleanup(tt.Close)
			tt.Advance(300 * time.Millisecond)
			show.Set(true)
			tt.Frame()
			initial := tt.Image()
			if got := initial.RGBAAt(200, 145).R; got < 245 {
				t.Fatalf("entire popup flashed before layout, pixel=%d", got)
			}
			tt.Advance(15 * time.Millisecond)
			open := tt.Image()
			nearY, farY := 88, 192
			if above {
				nearY, farY = farY, nearY
			}
			near, far := open.RGBAAt(70, nearY).R, open.RGBAAt(195, farY).R
			if near > 140 || far < 225 {
				t.Fatalf("opening did not start at the trigger, near=%d far=%d", near, far)
			}
			box, ok := tt.Find("Popup")
			tt.Advance(210 * time.Millisecond)
			final, shown := tt.Find("Popup")
			if !ok || !shown || box != final || tt.Image().RGBAAt(200, 145).R > 10 {
				t.Fatalf("panel did not fully resolve in place %v -> %v", box, final)
			}
		})
	}
}

func TestRemovedRowClosesGapWithoutKeepingItsAction(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(fmt.Sprint(reduced), func(t *testing.T) {
			removed := ui.NewSignal(false)
			tt := ui.NewTester(func() {
				if reduced {
					ui.Current().SetMotion(ui.MotionReduced)
				} else {
					ui.Current().SetMotion(ui.MotionFull)
				}
				ui.Column().Style(s.Padding(8), s.Gap(4)).Children(func() {
					ui.For(func() []string {
						if removed.Get() {
							return []string{"After"}
						}
						return []string{"Remove", "After"}
					}, func(name string) string { return name }, func(name string) {
						ui.Row().Style(RowExit(), s.Width(180), s.Height(50)).Children(func() {
							ui.Button(name).OnClick(func() {
								if name == "Remove" {
									t.Fatal("removed action remained live")
								}
							})
						})
					})
				})
			}, 220, 140)
			t.Cleanup(tt.Close)
			tt.Advance(time.Second)
			start, ok := tt.Find("After")
			if !ok {
				t.Fatal("second row missing")
			}
			action, found := tt.Find("Remove")
			if !found {
				t.Fatal("remove action missing")
			}
			removed.Set(true)
			tt.Frame()
			if _, found := tt.Find("Remove"); found {
				t.Fatal("deleted row still exposed")
			}
			tt.ClickAt(action.Center())
			tt.Advance(32 * time.Millisecond)
			mid, _ := tt.Find("After")
			tt.Advance(220 * time.Millisecond)
			end, ok := tt.Find("After")
			if !ok || end.Y >= start.Y || mid.Y >= start.Y || mid.Y < end.Y || (mid.Y == end.Y) != reduced {
				t.Fatalf("gap start=%v mid=%v end=%v reduced=%v", start, mid, end, reduced)
			}
		})
	}
}

func TestSwapGlyphChangesPaintInAFixedSlot(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(fmt.Sprint(reduced), func(t *testing.T) {
			icon := ui.NewSignal(assets.Icon("copy"))
			tt := ui.NewTester(func() {
				if reduced {
					ui.Current().SetMotion(ui.MotionReduced)
				} else {
					ui.Current().SetMotion(ui.MotionFull)
				}
				ui.Row().Style(s.Padding(10), s.Gap(6), s.TextColor(s.RGB(0, 0, 0)), s.Background(s.RGB(255, 255, 255))).Children(func() {
					SwapGlyph(icon.Get, 28)
					ui.Text("Next")
				})
			}, 148, 64)
			t.Cleanup(tt.Close)
			initial := tt.Image()
			slot, ok := tt.Find("Next")
			tt.Advance(time.Second)
			start := tt.Image()
			if !ok || !bytes.Equal(initial.Pix, start.Pix) {
				t.Fatal("copy icon animated on mount")
			}
			icon.Set(assets.Icon("check"))
			tt.Frame()
			tt.Advance(54 * time.Millisecond)
			mid := tt.Image()
			now, _ := tt.Find("Next")
			tt.Advance(200 * time.Millisecond)
			end := tt.Image()
			final, _ := tt.Find("Next")
			if now != slot || final != slot || bytes.Equal(mid.Pix, start.Pix) || bytes.Equal(end.Pix, start.Pix) || bytes.Equal(mid.Pix, end.Pix) != reduced {
				t.Fatal("glyph animation changed layout, skipped the swap, or ignored reduced motion")
			}
		})
	}
}

func TestFeedbackFollowsStateAndMotionPreference(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(fmt.Sprint(reduced), func(t *testing.T) {
			count, attempt := ui.NewSignal(2), ui.NewSignal(3)
			tt := ui.NewTester(func() {
				if reduced {
					ui.Current().SetMotion(ui.MotionReduced)
				} else {
					ui.Current().SetMotion(ui.MotionFull)
				}
				ui.Column().Style(s.Padding(20), s.Gap(20), s.Background(s.RGB(255, 255, 255))).Children(func() {
					box := func() ui.Element { return ui.Box().Style(s.Width(40), s.Height(20), s.Background(s.RGB(0, 0, 0))) }
					PulseCount(box(), count.Get)
					ShakeInvalid(box(), attempt)
					SuccessMark(40, s.RGB(5, 5, 5))
				})
			}, 100, 150)
			t.Cleanup(tt.Close)
			tt.Advance(50 * time.Millisecond)
			open := tt.Image()
			tt.Advance(500 * time.Millisecond)
			rest := tt.Image()
			top := rest.PixOffset(0, 93)
			if !bytes.Equal(open.Pix[:top], rest.Pix[:top]) {
				t.Fatal("mount replayed a previous count or pairing error")
			}
			if bytes.Equal(open.Pix[top:], rest.Pix[top:]) != reduced || rest.RGBAAt(38, 125).R > 120 {
				t.Fatal("the success check did not finish or ignored the motion preference")
			}
			attempt.Set(4)
			count.Set(3)
			tt.Frame()
			tt.Advance(58 * time.Millisecond)
			during := tt.Image()
			for _, span := range [][2]int{{10, 49}, {50, 90}} {
				start, end := rest.PixOffset(0, span[0]), rest.PixOffset(0, span[1])
				if bytes.Equal(during.Pix[start:end], rest.Pix[start:end]) != reduced {
					t.Fatalf("feedback region %v ignored change or preference", span)
				}
			}
			tt.Advance(300 * time.Millisecond)
			if !bytes.Equal(tt.Image().Pix, rest.Pix) {
				t.Fatal("feedback did not settle")
			}
		})
	}
}

func TestHoldDeletePaintsAndClearsProgress(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Current().SetMotion(ui.MotionFull)
		ui.Row().Style(s.Padding(12)).Children(func() {
			HoldDelete("Delete", nil, func() { t.Fatal("early release submitted") }).Style(s.Width(180))
		})
	}, 240, 80)
	t.Cleanup(tt.Close)
	box, ok := tt.Find("Delete")
	if !ok {
		t.Fatal("missing button")
	}
	at := box.Center()
	tt.MoveTo(at)
	tt.Advance(300 * time.Millisecond)
	start := tt.Image()
	x0, x1, y := int(box.X+box.W*.25), int(box.X+box.W*.75), int(box.Y+4)
	// Advance renders one extra frame of 16ms.
	const frame = 16 * time.Millisecond
	pressed := tt.Now()
	tt.Press(at, 0)
	tt.Advance(DeleteHold/2 - tt.Now().Sub(pressed) - frame)
	during := tt.Image()
	if during.RGBAAt(x0, y) == during.RGBAAt(x1, y) {
		t.Fatal("a one-second press did not paint a partial fill")
	}
	released := tt.Now()
	tt.Release(at)
	tt.Advance(deleteReset - tt.Now().Sub(released) - frame)
	if elapsed := tt.Now().Sub(released); elapsed != 200*time.Millisecond {
		t.Fatalf("measured reset after %v", elapsed)
	}
	end := tt.Image()
	if end.RGBAAt(x0, y) != start.RGBAAt(x0, y) || end.RGBAAt(x1, y) != start.RGBAAt(x1, y) {
		t.Fatal("released fill still visible after 200ms")
	}
}
