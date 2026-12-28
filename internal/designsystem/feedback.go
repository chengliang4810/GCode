package designsystem

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Counter rolls digits within the same unit. A rollover such as 59s to 1m
// changes the scale, so comparing the printed numbers would reverse direction.
func Counter(read func() string) ui.Element {
	digits := s.FontFeatures("tnum")
	if mountedPreferences().ReduceMotion {
		return ui.Text(read).Style(digits)
	}
	shown := ui.NewSignal("")
	text := ui.Text(shown.Get).Style(digits)
	transition := ui.ContentTransition{Animation: ui.Animation{Duration: 175 * time.Millisecond, Ease: easeOut}}
	ui.Watch(read, func(next, prev string) {
		roll := counterUnits(next) == counterUnits(prev)
		if prev == "" || transition.Numeric != roll {
			transition.Numeric = roll
			text.ContentTransition(transition)
		}
		shown.Set(next)
	})
	return text
}

func counterUnits(value string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return -1
		}
		return r
	}, value)
}

// PulseCount emphasizes deliberate count changes without moving adjacent controls.
func PulseCount(count ui.Element, value func() int) {
	scale := ui.NewAnimated(1, ui.Snappy)
	count.Style(ui.LivePose(ui.AnimatedPose{Scale: scale}))
	first := true
	ui.Watch(value, func(_, _ int) {
		if !first {
			scale.Play([]ui.Keyframe{
				{Value: 1}, {At: 105 * time.Millisecond, Value: 1.14, Ease: ui.EaseOut},
				{At: 275 * time.Millisecond, Value: 1, Ease: ui.EaseInOut},
			})
		}
		first = false
	})
}

// ShakeInvalid is triggered by a rejected submission, never by typing.
func ShakeInvalid(field ui.Element, attempt *ui.Signal[int]) {
	x := ui.NewAnimated(0, ui.Snappy)
	field.Style(ui.LivePose(ui.AnimatedPose{X: x}))
	first := true
	ui.Watch(attempt.Get, func(next, _ int) {
		if first || next == 0 {
			first = false
			return
		}
		x.Play([]ui.Keyframe{
			{Value: 0}, {At: 50 * time.Millisecond, Value: -5}, {At: 110 * time.Millisecond, Value: 5},
			{At: 170 * time.Millisecond, Value: -3}, {At: 225 * time.Millisecond, Value: 2},
			{At: 280 * time.Millisecond, Value: 0},
		})
	})
}

// SwapGlyph keeps the outgoing icon out of layout while the next one resolves.
func SwapGlyph(icon func() *ui.SVG, size float32) {
	slot := ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true))
	slot.Children(func() {
		first := true
		ui.DynamicOn(icon, func(glyph *ui.SVG) {
			image := ui.Icon(glyph).Style(s.Width(size), s.Height(size))
			if mountedPreferences().ReduceMotion {
				return
			}
			image.Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseInOut}}),
				s.Exit(s.Opacity(0), s.Blur(2), s.Scale(.82)))
			if !first {
				image.Style(s.Enter(s.Opacity(0), s.Blur(2), s.Scale(.82)))
			}
			first = false
		})
	})
}

// SuccessMark closes the arc before drawing the check along its actual path.
func SuccessMark(size float32, color s.Color) {
	mark := ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true))
	stroke := ui.NewAnimated(0, ui.Animation{Duration: 390 * time.Millisecond, Ease: ui.Linear})
	stroke.Set(1)
	ui.Effect(func() { stroke.Get(); mark.Repaint() })
	mark.Draw(func(p *ui.Painter, r ui.Rect) {
		progress := stroke.Peek()
		center := r.Center()
		var ring, tick ui.Path
		ring.Circle(center.X, center.Y, size*.425).Trim(0, .63+.37*min(1, progress/.4))
		p.StrokePath(&ring, size*.095, color)
		if progress > .4 {
			tick.MoveTo(r.X+size*.28, r.Y+size*.51).LineTo(r.X+size*.44, r.Y+size*.66).
				LineTo(r.X+size*.73, r.Y+size*.35).Trim(0, ui.EaseOut((progress-.4)/.6))
			p.StrokePath(&tick, size*.1, color)
		}
	})
}
