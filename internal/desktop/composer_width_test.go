package desktop

import (
	"fmt"
	"math"
	"testing"
	"time"

	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func TestComposerWidthFollowsConversationSetting(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, windowWidth := range []int{900, 1680} {
			t.Run(fmt.Sprintf("dark=%t/window=%d", dark, windowWidth), func(t *testing.T) {
				a := testApp(t)
				firstID := a.state.Sessions[0].ID
				a.palette = design.Palette("gcode", dark)
				a.selectSession(firstID)
				a.expanded["session-info-user"] = true
				a.expanded["session-info"] = false
				tt := ui.NewTester(a.View, float32(windowWidth), 880)
				for _, width := range []float64{560, 1200, 736, 560} {
					snapshot := a.state
					snapshot.Revision++
					snapshot.Settings.Appearance.TranscriptWidth = width
					a.apply(snapshot)
					tt.Frame()
					tt.Advance(time.Second)
					if _, ok := tt.Find("Message"); !ok {
						t.Fatal("composer missing")
					}
					surface, viewport := a.composerSurface, a.conversationViewport
					want := min(viewport.W, float32(width)+32) - 32
					center := viewport.X + viewport.W/2
					if math.Abs(float64(surface.W-want)) > 1 ||
						math.Abs(float64(surface.X+surface.W/2-center)) > 1 {
						t.Fatalf("conversation width %v: surface=%+v, want width=%v centered at %v", width, surface, want, center)
					}
				}
			})
		}
	}
}
