package desktop

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSquadMemberFanAndStagger(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(fmt.Sprint(reduced), func(t *testing.T) {
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(design.Palette("", false).UI())
				if reduced {
					c.SetMotion(ui.MotionReduced)
				} else {
					c.SetMotion(ui.MotionFull)
				}
				ui.Row().Style(s.Padding(15), s.Gap(10), s.Background(s.Palette.Surface)).Children(func() {
					controlSquadMembers([]contracts.LegionMember{{Name: "Ada"}, {Name: "Ben"}, {Name: "Chi"}, {Name: "Dana"}, {Name: "Emil"}}, true)
					ui.Text("Next")
				})
			}, 270, 80)
			t.Cleanup(tt.Close)
			find := func(name string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(name)
				if !ok {
					t.Fatalf("missing %s", name)
				}
				return r
			}
			tt.Advance(160 * time.Millisecond)
			first := tt.Image()
			tt.Advance(205 * time.Millisecond)
			second := tt.Image()
			tt.Advance(600 * time.Millisecond)
			all := tt.Image()
			if bytes.Equal(first.Pix, second.Pix) != reduced || bytes.Equal(second.Pix, all.Pix) != reduced {
				t.Fatal("staggered entry did not follow motion preference")
			}
			left, right, next := find("Ada"), find("Dana, Emil"), find("Next")
			if left.X+left.W <= find("Ben").X {
				t.Fatal("avatars should overlap at rest")
			}
			tt.MoveTo(find("Ben").Center())
			tt.Advance(220 * time.Millisecond)
			if find("Ada").Center().X >= left.Center().X || find("Dana, Emil").Center().X <= right.Center().X || next != find("Next") {
				t.Fatal("hover should spread the group inside a fixed slot")
			}
			tt.MoveTo(ui.Point{X: 245, Y: 65})
			tt.Advance(220 * time.Millisecond)
			if left != find("Ada") || right != find("Dana, Emil") || next != find("Next") {
				t.Fatal("the group did not return to its resting positions")
			}
		})
	}
}

func TestConversationMarkKeepsNameAndSize(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(fmt.Sprint(reduced), func(t *testing.T) {
			tt := ui.NewTester(func() {
				if reduced {
					ui.Current().SetMotion(ui.MotionReduced)
				} else {
					ui.Current().SetMotion(ui.MotionFull)
				}
				ui.Box().Style(s.Width(360), s.Height(120)).Children(func() {
					controlConversationMark(func() float32 { return 0 })
				})
			}, 360, 120)
			t.Cleanup(tt.Close)
			tt.Advance(time.Second)
			start, ok := tt.Find("GCode")
			if !ok {
				t.Fatal("missing name")
			}
			original := tt.Image()
			tt.MoveTo(start.Center())
			tt.Advance(132 * time.Millisecond)
			if now, ok := tt.Find("GCode"); !ok || now != start || !bytes.Equal(tt.Image().Pix, original.Pix) {
				t.Fatalf("hover changed the wordmark or its geometry %v -> %v", start, now)
			}
			tt.Advance(500 * time.Millisecond)
			if !bytes.Equal(tt.Image().Pix, original.Pix) {
				t.Fatal("delayed motion changed the wordmark")
			}
		})
	}
}
