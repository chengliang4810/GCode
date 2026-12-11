package main

import (
	"math"
	"time"

	"github.com/egoist/mygo/plugins/loading"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type stepMotion uint8

const (
	stepMotionNone stepMotion = iota
	stepMotionPending
	stepMotionTerminal
	stepMotionWriting
)

func stepGlyph(k tokens, o stepOptions, color s.Color) {
	c := ui.Current()
	size := k.ActivityIcon
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if o.Motion == stepMotionNone || c.Instant() || c.Preferences().ReduceMotion {
		if o.Motion != stepMotionNone {
			color = k.AccentInk
		}
		// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(o.Glyph).Style(s.Width(size), s.Height(size), s.TextColor(color))
		return
	}
	switch o.Motion {
	case stepMotionTerminal:
		const blink = 550 * time.Millisecond
		// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		glyph := ui.Icon(icon("terminal-no-cursor")).Style(s.Width(size), s.Height(size), s.TextColor(color))
		now := c.Now()
		// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
		start := *ui.Local(glyph, "cursor-start", func() time.Time { return now })
		glyph.DrawOver(func(p *ui.Painter, r ui.Rect) {
			phase := max(0, p.Now().Sub(start)) % (2 * blink)
			p.RepaintAfter(blink - phase%blink)
			if phase < blink {
				scale := r.W / 16
				y := r.Y + 10.4*scale
				p.Line(r.X+8.4*scale, y, r.X+11.25*scale, y, 1.25*scale, color)
			}
		})
	case stepMotionWriting:
		const period = 1100 * time.Millisecond
		// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		glyph := ui.Box().Style(s.Width(size), s.Height(size))
		now := c.Now()
		start := *ui.Local(glyph, "writing-start", func() time.Time { return now })
		glyph.Draw(func(p *ui.Painter, r ui.Rect) {
			p.RepaintAfter(33 * time.Millisecond)
			phase := float64(max(0, p.Now().Sub(start))%period) / float64(period)
			stroke := float32(math.Sin(math.Pi * phase))
			pen := ui.Rect{X: r.X + r.W*(.04+.16*stroke), Y: r.Y + r.H*(.04+.10*stroke), W: r.W * .8, H: r.H * .8}
			p.Image(o.Glyph, pen, ui.Contain)
		})
	case stepMotionPending:
		// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Width(size), s.Height(size), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			workingIndicator(color)
		})
	}
}

const workingIndicatorSize = 10

func workingIndicator(color s.Color) {
	c := ui.Current()
	loading.Slide(loading.Options{
		Size: workingIndicatorSize, Color: color, Paused: c.Instant(),
	}).AccessHidden(true)
}

func drawWorkingContent(k tokens, display mobileWorkingDisplay, showCaption bool) {
	if !display.retry {
		// TODO(mygo 1.0): workingIndicator no longer takes a context: give the key to the element it makes with .Key
		workingIndicator(k.Muted)
	}
	if showCaption || display.retry {
		// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(display.caption).Key("working-caption").Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
	}
	if display.elapsed != "" {
		// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(display.elapsed).Key("working-elapsed").Style(s.FontSize(k.Caption), s.TextColor(k.Muted), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true))
	}
}
