package desktop

import (
	"fmt"
	"math"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"

	"github.com/egoist/mygo/plugins/loading"
	"github.com/egoist/mygo/ui"
)

// The indicator slot is the shared control size: the trunk under a running
// group starts at the slot's center whichever indicator is chosen, and the
// settings preview draws at the same size. The choices are the built-in dots
// and every indicator the loading plugin ships.
func TestActivityIndicatorSlotAndChoices(t *testing.T) {
	if activityGlyphSize != design.Controls().IndicatorSize || activityGlyphSize != 12 {
		t.Fatalf("indicator slot %v left the shared control size %v", activityGlyphSize, design.Controls().IndicatorSize)
	}
	if activityDotsSize > activityGlyphSize {
		t.Fatalf("the dots %v do not fit the slot %v", activityDotsSize, activityGlyphSize)
	}
	all := loading.All()
	options := activityIndicatorOptions()
	if len(options) != len(all)+1 || options[0] != (settingOption{"", "Dots"}) {
		t.Fatalf("choices = %+v", options)
	}
	for i, s := range all {
		if options[i+1] != (settingOption{s.Name, s.Name}) {
			t.Fatalf("choice %d = %+v, want the plugin's %q", i+1, options[i+1], s.Name)
		}
	}
}

// A running tool group shows the chosen indicator in front of its status, in
// the slot the dots use, so the caption and the trunk stay put whichever one
// is chosen; a name the plugin does not have shows the dots again.
func TestTranscriptActivityIndicatorFollowsAppearance(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark-%t", dark), func(t *testing.T) {
			a := testApp(t, "default")
			a.state.Settings.Appearance.ReduceMotion = true
			started := time.Date(2026, 11, 27, 8, 0, 0, 0, time.UTC)
			a.now = func() time.Time { return started.Add(17 * time.Second) }
			for i := range a.state.Sessions {
				if a.state.Sessions[i].ID == "chat-0" {
					a.state.Sessions[i].Status = contracts.Working
				}
			}
			m := activityFixture()
			m.Streaming = true
			m.Blocks = []contracts.Block{m.Blocks[0], m.Blocks[1]}
			a.state.Runs = []contracts.Run{{ID: m.TurnID, SessionID: m.SessionID, Status: runStatusRunning, StartedAt: started}}
			a.state.Messages[m.SessionID] = []contracts.Message{m}
			tt := transcriptTester(t, a, &m, 760, 700, dark)
			const caption = "Reading README.md…"
			if countExactLabels(tt.Texts(), caption) != 1 {
				t.Fatalf("status missing: %v", tt.Texts())
			}
			if tt.HasText("Working") {
				t.Fatal("the built-in dots carry a name of their own")
			}
			want, _ := tt.Find(caption)
			header, headerOK := tt.Find(activityLabel(t, a, m.SessionID) + ": " + caption)
			railX := want.X - activityTextGap - activityGlyphSize/2
			if !headerOK || math.Abs(float64(header.X+activityTrunkX-railX)) > .01 {
				t.Fatalf("trunk must start at the status slot's center: header=%+v caption=%+v", header, want)
			}
			for _, s := range loading.All() {
				a.state.Settings.Appearance.ActivityIndicator = s.Name
				tt.Frame()
				got, ok := tt.Find(caption)
				if !ok || got != want {
					t.Fatalf("%s moved the caption: %+v want %+v", s.Name, got, want)
				}
				indicator, ok := tt.Find("Working")
				if !ok {
					t.Fatalf("%s did not draw its indicator: %v", s.Name, tt.Texts())
				}
				if indicator.H != activityGlyphSize || math.Abs(float64(indicator.X+indicator.W/2-railX)) > .01 {
					t.Fatalf("%s left the slot: %+v caption %+v", s.Name, indicator, want)
				}
				if indicator.Y < header.Y-.01 || indicator.Y+indicator.H > header.Y+header.H+.01 {
					t.Fatalf("%s left the status row: %+v header %+v", s.Name, indicator, header)
				}
				painted := false
				for try := 0; try < 4 && !painted; try++ {
					painted = indicatorPaintsIn(tt, indicator, a.palette.Background)
					if !painted {
						tt.Advance(250 * time.Millisecond)
					}
				}
				if !painted {
					t.Fatalf("%s painted nothing in its slot %+v", s.Name, indicator)
				}
			}
			a.state.Settings.Appearance.ActivityIndicator = "No such indicator"
			tt.Frame()
			if tt.HasText("Working") {
				t.Fatal("an unknown indicator name did not fall back to the dots")
			}
			if got, _ := tt.Find(caption); got != want {
				t.Fatalf("the fallback moved the caption: %+v want %+v", got, want)
			}
		})
	}
}

// indicatorPaintsIn reports whether anything in r differs from the background.
func indicatorPaintsIn(tt *ui.Tester, r ui.Rect, background ui.Color) bool {
	frame := tt.Image()
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			p := frame.RGBAAt(x, y)
			if absChannel(p.R, background.R) > 3 || absChannel(p.G, background.G) > 3 || absChannel(p.B, background.B) > 3 {
				return true
			}
		}
	}
	return false
}
