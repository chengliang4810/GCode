package desktop

import (
	"time"

	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) composerGreeting(amount float32) {
	c := ui.Current()
	now := c.Now().Local()
	_, minute, second := now.Clock()
	// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
	c.After(time.Hour - time.Duration(minute)*time.Minute - time.Duration(second)*time.Second - time.Duration(now.Nanosecond()))
	slot := ui.Column().Key("composer-greeting-slot").Style(s.Width(s.Fill), s.NoShrink(true), s.Overflow(s.Clip), s.Opacity(amount))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
	label := ui.Local(slot, "label", func() ui.Handle { return ui.Handle{} })
	if height := label.Bounds().H; height > 0 {
		// Keep the departing heading in layout while the dock clock collapses
		// its space, rather than removing it on the send frame.
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		slot.Height((height + 24) * amount)
	}
	slot.Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		ui.Text(tr(composerGreetingKey(now.Hour()))).Key("composer-greeting").
			Bind(label).Style(s.Width(s.Fill), s.MinWidth(0), s.NoShrink(true), s.Margin(0, 0, 24, 0), s.TextAlign(s.Center), s.FontSize(design.TextSize(design.TextTitleLarge)), s.FontWeight(s.Bold), s.TextColor(a.palette.Text))
	})
}

func composerGreetingKey(hour int) string {
	switch {
	case hour < 5 || hour >= 23:
		return "It's late—remember to take care of yourself."
	case hour < 9:
		return "Morning, ready when you are"
	case hour < 12:
		return "Morning, how can I help?"
	case hour < 14:
		return "Noon break?"
	case hour < 18:
		return "Good afternoon! Leave the rest to me."
	default:
		return "Evening, nice work today"
	}
}
