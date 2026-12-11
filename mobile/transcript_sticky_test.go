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
	scroll := ui.NewScrollState()
	tt := ui.NewTester(func() {
		var list *ui.ListElement[int, int]
		list = ui.List([]int{0, 1}, func(i int) int { return i }, func(i int, _ ui.ListRow) {
			if i == 0 {
				a.transcriptActivity(phoneTokens(ui.Current().Theme()), contracts.Message{}, group, mobileWorkingDisplay{}, func() {
					list.ScrollTo(i, s.Start)
				})
			} else {
				ui.Box().Style(s.Height(900))
			}
		})
		list.Style(s.Width(s.Fill), s.Height(s.Fill)).TrackScroll(scroll)
	}, 320, 400)
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Scroll(ui.Point{X: 160, Y: 200}, 0, 500)
	header, ok := tt.AccessByRole(ui.RoleDisclosure, label)
	if !ok || header.Bounds.Y != 0 || scroll.Y() < 100 {
		t.Fatalf("header did not stay at the top while scrolling: %+v, found=%t, scroll=%v", header.Bounds, ok, scroll.Y())
	}
	bounds := header.Bounds
	tt.ClickAt(ui.Point{X: bounds.X + bounds.W - 40, Y: bounds.Y + bounds.H/2})
	tt.Advance(time.Second)
	if tt.HasText("Activity step") || scroll.Y() != 0 {
		t.Fatalf("clicking trailing space did not collapse the group at the top: scroll=%v", scroll.Y())
	}
}
