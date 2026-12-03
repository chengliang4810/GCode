package desktop

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

var dialogEnterAnimation = ui.Animation{
	Duration: 180 * time.Millisecond,
	Ease:     ui.CubicBezier(0.22, 1, 0.36, 1),
}

func (a *App) animateDialogEntry(c *ui.Context, panel ui.Element) {
	if a.reduceMotion(c) {
		return
	}
	entered := ui.Local(panel, "dialog-entered", func() bool { return false })
	pose := ui.Pose{}
	if !*entered {
		pose = ui.Pose{Scale: .96, Fade: .24}
		*entered = true
		c.Invalidate()
	}
	panel.AnimatePose(pose, dialogEnterAnimation)
}

func (a *App) configureMotion(c *ui.Context) {
	settings := a.state.Settings.Appearance
	motion := ui.MotionSystem
	switch strings.ToLower(settings.MotionPreference) {
	case "off", "full":
		motion = ui.MotionFull
	case "on", "reduced", "reduce":
		motion = ui.MotionReduced
	}
	if settings.ReduceMotion || settings.PauseInBackground && a.win != nil && !a.win.IsFocused() {
		motion = ui.MotionReduced
	}
	// A wheel's notch scrolls the view at once, as the reference does: its
	// list takes the notch's distance in the frame that receives it. A glide
	// spent a frame rebuilding the whole conversation for each step of the
	// travel, so the setting below no longer asks for one.
	c.SetMotionPreferences(&ui.MotionPreferences{Motion: motion, SmoothScrolling: false})
}

func (a *App) reduceMotion(c *ui.Context) bool {
	settings := a.state.Settings.Appearance
	if settings.ReduceMotion {
		return true
	}
	if settings.PauseInBackground && a.win != nil && !a.win.IsFocused() {
		return true
	}
	switch strings.ToLower(settings.MotionPreference) {
	case "reduced", "reduce", "on":
		return true
	case "full", "off":
		return false
	default:
		return c.Preferences().ReduceMotion
	}
}
