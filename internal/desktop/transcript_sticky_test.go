package desktop

import (
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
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
	list := newTranscriptScroll()
	underlay := s.RGB(100, 110, 120)
	// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
	scroll := ui.NewScrollState()
	tt := ui.NewTester(func() {
		c := ui.Current()
		// The fixture app has no resolved palette outside a window build, and
		// the header's backdrop only exists once it has a color.
		a.palette = design.Palette("gcode-dark", true)
		c.SetTheme(a.palette.UI())
		c.Root().Style(s.Background(underlay))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.transcriptList(list, func() []conversationRow { return []conversationRow{{Key: "group"}, {Key: "tail"}} }, func(i int) {
				if i == 0 {
					a.activityGroup(group, contracts.Message{}, "", list)
				} else {
					ui.Box().Style(s.Height(900))
				}
			}).Style(s.Width(s.Fill), s.Height(s.Fill)).TrackScroll(scroll)
			list.jump(0, s.Start, false)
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
	tt.Scroll(ui.Point{X: 180, Y: 200}, 0, 500)
	header, ok = tt.Find(label)
	if !ok || header.Y != 0 || scroll.Y() < 100 {
		t.Fatalf("header did not stay at the top while scrolling: %+v, found=%t", header, ok)
	}
	// Without glass over the window material the stuck band takes the
	// window root's own fill, not the darker window background.
	tt.SetVibrancy(false)
	tt.Frame()
	shell := a.palette.Shell
	if got := trailingPixel(header); got != [3]uint8{shell.R, shell.G, shell.B} {
		t.Fatalf("stuck header did not hide the rows scrolling under it: %v", got)
	}
	tt.ClickAt(ui.Point{X: header.X + header.W - 40, Y: header.Y + header.H/2})
	tt.Advance(time.Second)
	if a.expanded["activity-open:"+group.ID] {
		t.Fatalf("clicking the trailing space did not collapse the group: %+v", header)
	}
	if header, ok = tt.Find(label); !ok || header.Y != 0 {
		t.Fatalf("collapsed header left the viewport: %+v, found=%t", header, ok)
	}
}

// Where the shell is frosted glass over the window material, the held activity
// header lets the page show through a progressive blur instead of painting a
// dark band over it: the band's colour stays the page's own.
func TestActivityStickyHeaderBlursOverGlass(t *testing.T) {
	a := testApp(t, "default")
	blocks := make([]contracts.Block, 80)
	for i := range blocks {
		blocks[i] = contracts.Block{ID: string(rune('a' + i)), Kind: "reasoning", Text: "Activity step"}
	}
	group := transcriptRow{ID: "long-group", Activity: blocks, Summary: contracts.SummarizeActivity(blocks)}
	label := "Activity: " + group.Summary.Label()
	list := newTranscriptScroll()
	underlay := s.RGB(100, 110, 120)
	scroll := ui.NewScrollState()
	tt := ui.NewTester(func() {
		c := ui.Current()
		a.palette = design.Palette("gcode-dark", true)
		c.SetTheme(a.palette.UI())
		c.Root().Style(s.Background(underlay))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.transcriptList(list, func() []conversationRow { return []conversationRow{{Key: "group"}, {Key: "tail"}} }, func(i int) {
				if i == 0 {
					a.activityGroup(group, contracts.Message{}, "", list)
				} else {
					ui.Box().Style(s.Height(900))
				}
			}).Style(s.Width(s.Fill), s.Height(s.Fill)).TrackScroll(scroll)
			list.jump(0, s.Start, false)
		})
	}, 360, 400)
	tt.SetVibrancy(true)
	tt.SetReduceMotion(true)
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Scroll(ui.Point{X: 180, Y: 200}, 0, 500)
	tt.Advance(50 * time.Millisecond)
	header, ok := tt.Find(label)
	if !ok || header.Y != 0 || scroll.Y() < 100 {
		t.Fatalf("header did not stay at the top while scrolling: %+v, found=%t", header, ok)
	}
	pixel := tt.Image().RGBAAt(int(header.X+header.W-40), int(header.Y+header.H/2))
	background := a.palette.Background
	if pixel.R == background.R && pixel.G == background.G && pixel.B == background.B {
		t.Fatalf("stuck header painted the window background over the glass: %+v", pixel)
	}
	if absChannel(pixel.R, underlay.R) > 24 || absChannel(pixel.G, underlay.G) > 24 || absChannel(pixel.B, underlay.B) > 24 {
		t.Fatalf("stuck header left the page's colour: %+v, page %+v", pixel, underlay)
	}
}
