package ui

import (
	"testing"
	"time"
)

func TestTooltipWhenTruncatedFollowsLayout(t *testing.T) {
	width := float32(70)
	const hint = "The complete explanation"
	tt, now := clockTester(func(c *context) {
		ctx := makeContext(c)
		Column(ctx).Padding(50).Children(func() {
			anchor := ButtonBase(ctx.Key("details")).Label("Details").Width(width)
			anchor.Children(func() {
				label := Text(ctx, "Long name for these details").SingleLine().Shrink(1)
				TooltipWhenTruncated(anchor, label, hint)
			})
		})
	}, 440, 220)
	anchor, ok := tt.Find("Details")
	if !ok {
		t.Fatal("missing tooltip anchor")
	}
	tick := ticker(tt, now)
	tt.Move(anchor.X+10, anchor.Y+10)
	tick(time.Second)
	if !tt.HasText(hint) {
		t.Fatal("a truncated label did not show its tooltip")
	}
	width = 300
	tt.Frame()
	tick(time.Second)
	if tt.HasText(hint) {
		t.Fatal("the tooltip survived after the full label fit")
	}
}
