package desktop

import (
	"time"

	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func (a *App) composerGreeting(c *ui.Context, amount float32) {
	now := c.Now().Local()
	_, minute, second := now.Clock()
	c.After(time.Hour - time.Duration(minute)*time.Minute - time.Duration(second)*time.Second - time.Duration(now.Nanosecond()))
	slot := ui.Column(c.Key("composer-greeting-slot")).FillWidth().Shrink(0).Clip().Opacity(amount)
	label := ui.Local(slot, "label", func() ui.Handle { return ui.Handle{} })
	if height := label.Bounds(c).H; height > 0 {
		// Keep the departing heading in layout while the dock clock collapses
		// its space, rather than removing it on the send frame.
		slot.Height((height + 24) * amount)
	}
	slot.Children(func() {
		ui.Text(c.Key("composer-greeting"), tr(c, composerGreetingKey(now.Hour()))).
			Bind(label).FillWidth().MinWidth(0).Shrink(0).Margin(0, 0, 24, 0).Wrap().TextAlign(ui.Center).
			FontSize(design.TextSize(c, design.TextTitleLarge)).Bold().TextColor(a.palette.Text)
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
