package desktop

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var dialogEnterAnimation = ui.Animation{
	Duration: 180 * time.Millisecond,
	Ease:     ui.CubicBezier(0.22, 1, 0.36, 1),
}

func (a *App) animateDialogEntry(panel ui.Element) {
	if a.reduceMotion() {
		return
	}
	panel.Style(ui.Animate(&ui.Transition{Animation: dialogEnterAnimation}),
		s.Enter(s.Pose(s.Transform{Scale: .96}), s.Opacity(.76)))
}

func (a *App) configureMotion() {
	c := ui.Current()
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
	c.SetMotion(motion)
}

func (a *App) reduceMotion() bool {
	c := ui.Current()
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
