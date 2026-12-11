package main

import (
	"strconv"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/transcript"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestTranscriptActivityStickyHeader(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	blocks := make([]contracts.Block, 80)
	for i := range blocks {
		blocks[i] = contracts.Block{ID: strconv.Itoa(i), Kind: "reasoning", Text: "Activity step"}
	}
	group := transcript.LayoutRow{Activity: blocks, Summary: contracts.SummarizeActivity(blocks)}
	label := "Activity: " + transcript.SummaryLabel(a.language, group.Summary)
	// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
	var list ui.ListState
	// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
	var scroll ui.ScrollState
	tt := ui.NewTester(func() {
		// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
		ui.List(&list, 2, func(i int) {
			if i == 0 {
				// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
				a.transcriptActivity(phoneTokens(), contracts.Message{}, group, mobileWorkingDisplay{}, func() {
					list.ScrollTo(i, s.Start)
				})
			} else {
				ui.Box().Style(s.Height(900))
			}
		}).Style(s.Width(s.Fill), s.Height(s.Fill)).TrackScroll(&scroll)
	}, 320, 400)
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Scroll(160, 200, 0, 500)
	header, ok := tt.AccessByRole(ui.RoleDisclosure, label)
	if !ok || header.Bounds.Y != 0 || scroll.Y < 100 {
		t.Fatalf("header did not stay at the top while scrolling: %+v, found=%t, scroll=%v", header.Bounds, ok, scroll.Y)
	}
	bounds := header.Bounds
	tt.ClickAt(bounds.X+bounds.W-40, bounds.Y+bounds.H/2)
	tt.Advance(time.Second)
	if tt.HasText("Activity step") || scroll.Y != 0 {
		t.Fatalf("clicking trailing space did not collapse the group at the top: scroll=%v", scroll.Y)
	}
}
