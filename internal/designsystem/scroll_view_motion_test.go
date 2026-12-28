package designsystem

import (
	"fmt"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestEdgeStretchNeverChangesScrollLimits(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(fmt.Sprint(reduced), func(t *testing.T) {
			scroll := ui.NewScrollState()
			tt := ui.NewTester(func() {
				if reduced {
					ui.Current().SetMotion(ui.MotionReduced)
				} else {
					ui.Current().SetMotion(ui.MotionFull)
				}
				ScrollViewport(scroll).Label("area").Style(s.Width(200), s.Height(160)).Children(func() {
					ui.Box().Style(s.Width(180), s.Height(600), s.NoShrink(true))
				})
			}, 260, 220)
			t.Cleanup(tt.Close)
			tt.Frame()
			r, _ := tt.Find("area")
			if scroll.MaxY() < 400 {
				t.Fatal("test has no scrollable content")
			}
			tt.Wheel(r.Center(), 0, 40, true, 0)
			if got, _ := tt.Find("area"); got != r || scroll.Y() != 40 {
				t.Fatalf("ordinary scroll: %+v offset %g", got, scroll.Y())
			}
			for _, dy := range []float32{1000, -1000} {
				tt.Wheel(r.Center(), 0, dy, true, 0)
				got, _ := tt.Find("area")
				if reduced && got != r || !reduced && (got.H <= r.H || got.H > r.H+6) {
					t.Fatalf("edge got %+v from %+v", got, r)
				}
				want := float32(0)
				if dy > 0 {
					want = scroll.MaxY()
				}
				if scroll.Y() != want {
					t.Fatalf("offset=%g want=%g", scroll.Y(), want)
				}
				tt.Advance(300 * time.Millisecond)
				if settled, _ := tt.Find("area"); settled != r || scroll.Y() != want {
					t.Fatalf("did not settle: %+v offset %g", settled, scroll.Y())
				}
				tt.Wheel(r.Center(), 0, dy, false, 0)
				if wheel, _ := tt.Find("area"); wheel != r {
					t.Fatal("wheel moved viewport")
				}
			}
		})
	}
}
