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
	if o.Motion == stepMotionNone {
		drawStepGlyph(k, o, color, true)
		return
	}
	ui.DynamicOn(func() bool { return c.Instant() || c.Preferences().ReduceMotion }, func(still bool) {
		drawStepGlyph(k, o, color, still)
	})
}

func drawStepGlyph(k tokens, o stepOptions, color s.Color, still bool) {
	c := ui.Current()
	size := k.ActivityIcon
	if still {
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
		start := o.Start
		if start.IsZero() {
			start = c.Now()
		}
		glyph.DrawOver(func(p *ui.Painter, r ui.Rect) {
			phase := stepPhase(start, p.Now(), 2*blink)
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
		start := o.Start
		if start.IsZero() {
			start = c.Now()
		}
		glyph.Draw(func(p *ui.Painter, r ui.Rect) {
			p.RepaintAfter(33 * time.Millisecond)
			phase := float64(stepPhase(start, p.Now(), period)) / float64(period)
			stroke := float32(math.Sin(math.Pi * phase))
			pen := ui.Rect{X: r.X + r.W*(.04+.16*stroke), Y: r.Y + r.H*(.04+.10*stroke), W: r.W * .8, H: r.H * .8}
			p.Image(o.Glyph, pen, ui.Contain)
		})
	case stepMotionPending:
		// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Width(size), s.Height(size), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			workingIndicator(color, o.Start)
		})
	}
}

// stepPhase returns how far into period the frame at now is from the motion's
// anchor start. The anchor may come from another clock than the frame's, as a
// remote host's run time is from the phone's: the difference wraps into the
// period so the motion still runs, and a rebuilt row shows the same phase.
func stepPhase(start, now time.Time, period time.Duration) time.Duration {
	phase := now.Sub(start) % period
	if phase < 0 {
		phase += period
	}
	return phase
}

const workingIndicatorSize = 10

func workingIndicator(color s.Color, start time.Time) {
	c := ui.Current()
	loading.Slide(loading.Options{
		Size: workingIndicatorSize, Color: color, Start: start, Paused: c.Instant,
	}).AccessHidden(true)
}

func drawWorkingContent(k tokens, display mobileWorkingDisplay, showCaption bool) {
	if !display.retry {
		// TODO(mygo 1.0): workingIndicator no longer takes a context: give the key to the element it makes with .Key
		// The run's start anchors the phase, so a rebuilt indicator goes on instead of beginning again.
		workingIndicator(k.Muted, display.since)
	}
	if showCaption || display.retry {
		// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(display.caption).Key("working-caption").Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
	}
	if display.elapsed != nil {
		// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(display.elapsed).Key("working-elapsed").Style(s.FontSize(k.Caption), s.TextColor(k.Muted), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true))
	}
}
