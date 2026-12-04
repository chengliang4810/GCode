package main

import (
	"math"
	"time"

	"gcode/internal/designsystem"

	"github.com/egoist/mygo/ui"
)

const (
	workingDotSize  = 2.5
	workingDotPitch = 3.75
	workingDotSlot  = 2*workingDotPitch + workingDotSize
	workingDotCycle = 750 * time.Millisecond
	workingDotFrame = time.Second / 15
)

// workingIndicator shares the same fixed slot in the history footer and the
// activity group. Repaint just the drawing, without rebuilding the transcript.
func workingIndicator(c *ui.Context) {
	still := c.Preferences().ReduceMotion || c.Instant()
	glyph := ui.Box(c).Size(workingDotSlot, workingDotSlot).Shrink(0).AccessHidden(true)
	now := c.Now()
	start := *ui.Local(glyph, "start", func() time.Time { return now })
	colors := [...]ui.Color{ui.Hex("#B6D3EF"), ui.Hex("#EDB185"), ui.Hex("#F888A0")}
	glyph.Draw(func(p *ui.Painter, r ui.Rect) {
		var phase float64
		if !still {
			phase = float64(p.Now().Sub(start)%workingDotCycle) / float64(workingDotCycle)
			p.After(workingDotFrame)
		}
		for row := range colors {
			for col, color := range colors {
				if !still {
					// Stagger the pulse so it sweeps diagonally across the dots.
					wave := phase - float64(row+col)/8
					wave -= math.Floor(wave)
					color = color.Alpha(float32(0.25 + 0.75*(1-math.Abs(2*wave-1))))
				}
				p.Fill(ui.Rect{
					X: r.X + float32(col)*workingDotPitch, Y: r.Y + float32(row)*workingDotPitch,
					W: workingDotSize, H: workingDotSize,
				}, color, workingDotSize/2)
			}
		}
	})
}

func drawWorkingContent(c *ui.Context, k tokens, display mobileWorkingDisplay, grouped bool) {
	if !display.retry {
		workingIndicator(c.Key("working-indicator"))
	}
	label := ui.Text(c.Key("working-caption"), display.caption).FontSize(k.Body).TextColor(k.Muted).MinWidth(0).Shrink(1).SingleLine()
	if grouped && !c.Preferences().ReduceMotion {
		designsystem.ActivityShimmer(c, label, display.caption, k.Body, 0, k.Muted, k.Text)
	}
	if display.elapsed != "" {
		ui.Text(c.Key("working-elapsed"), display.elapsed).FontSize(k.Caption).TextColor(k.Muted).
			FontFeatures("tnum").SingleLine().Shrink(0)
	}
}
