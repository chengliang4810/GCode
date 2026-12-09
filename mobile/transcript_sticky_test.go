package main

import (
	"strconv"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/transcript"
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
	var list ui.ListState
	var scroll ui.ScrollState
	tt := ui.NewTester(func(c *ui.Context) {
		ui.List(c, &list, 2, func(i int) {
			if i == 0 {
				a.transcriptActivity(c, phoneTokens(c.Theme()), contracts.Message{}, group, mobileWorkingDisplay{}, func() {
					list.ScrollTo(i, ui.Start)
				})
			} else {
				ui.Box(c).Height(900)
			}
		}).Fill().TrackScroll(&scroll)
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
