package main

import (
	"math"
	"time"

	"gcode/internal/designsystem"

	"github.com/egoist/mygo/plugins/loading"
	"github.com/egoist/mygo/ui"
)

type stepMotion uint8

const (
	stepMotionNone stepMotion = iota
	stepMotionPending
	stepMotionTerminal
	stepMotionWriting
)

func stepGlyph(c *ui.Context, k tokens, o stepOptions, color ui.Color) {
	size := k.ActivityIcon
	if o.Motion == stepMotionNone || c.Instant() || c.Preferences().ReduceMotion {
		if o.Motion != stepMotionNone {
			color = k.AccentInk
		}
		ui.Icon(c, o.Glyph).Size(size, size).TextColor(color)
		return
	}
	switch o.Motion {
	case stepMotionTerminal:
		const blink = 550 * time.Millisecond
		glyph := ui.Icon(c, icon("terminal-no-cursor")).Size(size, size).TextColor(color)
		now := c.Now()
		start := *ui.Local(glyph, "cursor-start", func() time.Time { return now })
		glyph.DrawOver(func(p *ui.Painter, r ui.Rect) {
			phase := max(0, p.Now().Sub(start)) % (2 * blink)
			p.After(blink - phase%blink)
			if phase < blink {
				scale := r.W / 16
				y := r.Y + 10.4*scale
				p.Line(r.X+8.4*scale, y, r.X+11.25*scale, y, 1.25*scale, color)
			}
		})
	case stepMotionWriting:
		const period = 1100 * time.Millisecond
		glyph := ui.Box(c).Size(size, size)
		now := c.Now()
		start := *ui.Local(glyph, "writing-start", func() time.Time { return now })
		glyph.Draw(func(p *ui.Painter, r ui.Rect) {
			p.After(33 * time.Millisecond)
			phase := float64(max(0, p.Now().Sub(start))%period) / float64(period)
			stroke := float32(math.Sin(math.Pi * phase))
			pen := ui.Rect{X: r.X + r.W*(.04+.16*stroke), Y: r.Y + r.H*(.04+.10*stroke), W: r.W * .8, H: r.H * .8}
			p.Image(o.Glyph, pen, ui.Contain)
		})
	case stepMotionPending:
		ui.Row(c).Size(size, size).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			workingIndicator(c, color)
		})
	}
}

const workingIndicatorSize = 10

func workingIndicator(c *ui.Context, color ui.Color) {
	loading.Slide(c, loading.Options{
		Size: workingIndicatorSize, Color: color, Paused: c.Instant(),
	}).AccessHidden(true)
}

func drawWorkingContent(c *ui.Context, k tokens, display mobileWorkingDisplay, grouped bool) {
	if !display.retry {
		workingIndicator(c.Key("working-indicator"), k.Muted)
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
