package desktop

import (
	"testing"
	"time"

	"gcode/internal/contracts"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestActivityStickyHeaderCollapsesByClickingTrailingSpace(t *testing.T) {
	a := testApp(t, "default")
	blocks := make([]contracts.Block, 80)
	for i := range blocks {
		blocks[i] = contracts.Block{ID: string(rune('a' + i)), Kind: "reasoning", Text: "Activity step"}
	}
	group := transcriptRow{ID: "long-group", Activity: blocks, Summary: contracts.SummarizeActivity(blocks)}
	label := "Activity: " + group.Summary.Label()
	// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
	list := ui.ListState{}
	underlay := s.RGB(100, 110, 120)
	// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
	var scroll ui.ScrollState
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(a.palette.UI())
		c.Root().Style(s.Background(underlay))
		a.transcriptListScope(ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)), &list, "test", func() {
			// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
			ui.List(&list, 2, func(i int) {
				if i == 0 {
					a.activityGroup(group, contracts.Message{}, "")
				} else {
					ui.Box().Style(s.Height(900))
				}
			}).Style(s.Width(s.Fill), s.Height(s.Fill)).TrackScroll(&scroll)
		})
	}, 360, 400)
	header, ok := tt.Find(label)
	if !ok {
		t.Fatal("missing activity header")
	}
	trailingPixel := func(bounds ui.Rect) [3]uint8 {
		pixel := tt.Image().RGBAAt(int(bounds.X+bounds.W-40), int(bounds.Y+bounds.H/2))
		return [3]uint8{pixel.R, pixel.G, pixel.B}
	}
	if got := trailingPixel(header); got != [3]uint8{underlay.R, underlay.G, underlay.B} {
		t.Fatalf("header in its normal position painted a background: %v", got)
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Scroll(180, 200, 0, 500)
	header, ok = tt.Find(label)
	if !ok || header.Y != 0 || scroll.Y < 100 {
		t.Fatalf("header did not stay at the top while scrolling: %+v, found=%t", header, ok)
	}
	tt.ClickAt(header.X+header.W-40, header.Y+header.H/2)
	tt.Advance(time.Second)
	if a.expanded["activity-open:"+group.ID] {
		t.Fatalf("clicking the trailing space did not collapse the group: %+v", header)
	}
	if header, ok = tt.Find(label); !ok || header.Y != 0 {
		t.Fatalf("collapsed header left the viewport: %+v, found=%t", header, ok)
	}
}
