package desktop

import (
	"time"

	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) composerGreeting(amount func() float32) {
	c := ui.Current()
	now := c.Now().Local()
	hour := ui.NewSignal(now.Hour())
	var cancel func()
	var schedule func(time.Time)
	schedule = func(now time.Time) {
		delay := time.Hour - time.Duration(now.Minute())*time.Minute -
			time.Duration(now.Second())*time.Second - time.Duration(now.Nanosecond())
		cancel = c.After(delay, func() {
			now := c.Now().Local()
			hour.Set(now.Hour())
			schedule(now)
		})
	}
	schedule(now)
	ui.OnCleanup(func() { cancel() })

	height := ui.NewSignal(float32(0))
	ui.Column().Key("composer-greeting-slot").Style(
		s.Width(s.Fill), s.NoShrink(true), s.Overflow(s.Clip), s.Opacity(amount),
		s.Height(func() s.Length {
			if measured := height.Get(); measured > 0 {
				return s.Length((measured + 24) * amount())
			}
			return s.Auto
		}),
	).Children(func() {
		label := ui.Text(func() string { return tr(composerGreetingKey(hour.Get())) }).Key("composer-greeting").
			Style(s.Width(s.Fill), s.MinWidth(0), s.NoShrink(true), s.Margin(0, 0, 24, 0),
				s.TextAlign(s.Center), s.FontSize(design.TextSize(design.TextTitleLarge)), s.FontWeight(s.Bold), s.TextColor(a.palette.Text))
		ui.Watch(label.Size().Get, func(size, _ ui.Size) { height.Set(size.Height) })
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
