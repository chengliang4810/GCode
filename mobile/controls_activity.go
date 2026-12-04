package main

import (
	"github.com/egoist/mygo/plugins/loading"
	"github.com/egoist/mygo/ui"
)

const workingIndicatorSize = 10

func workingIndicator(c *ui.Context, color ui.Color) {
	loading.Slide(c, loading.Options{
		Size: workingIndicatorSize, Color: color, Paused: c.Instant(),
	}).AccessHidden(true)
}
