package desktop

import (
	"time"

	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func (a *App) composerGreeting(c *ui.Context) {
	now := c.Now().Local()
	_, minute, second := now.Clock()
	c.After(time.Hour - time.Duration(minute)*time.Minute - time.Duration(second)*time.Second - time.Duration(now.Nanosecond()))
	ui.Text(c.Key("composer-greeting"), tr(c, composerGreetingKey(now.Hour()))).
		FillWidth().MinWidth(0).Margin(0, 0, 24, 0).Wrap().TextAlign(ui.Center).
		FontSize(design.TextSize(c, design.TextTitleLarge)).Bold().TextColor(a.palette.Text)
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
