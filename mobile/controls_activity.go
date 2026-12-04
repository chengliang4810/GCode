package main

import (
	"gcode/internal/designsystem"

	"github.com/egoist/mygo/plugins/loading"
	"github.com/egoist/mygo/ui"
)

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
