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
	c := ui.Current()
	if a.reduceMotion() {
		return
	}
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	entered := ui.Local(panel, "dialog-entered", func() bool { return false })
	pose := s.Transform{}
	if !*entered {
		// TODO(mygo 1.0): style.Transform has no Fade: fade with s.Opacity(1 - fade) (Fade .24 was left out)
		pose = s.Transform{Scale: .96}
		*entered = true
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
	// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
	panel.AnimatePose(pose, dialogEnterAnimation)
}

func (a *App) configureMotion() {
	c := ui.Current()
	settings := a.state.Settings.Appearance
	// TODO(mygo 1.0): ui.MotionSystem is not in 1.0: see docs/ui/migration.md
	motion := ui.MotionSystem
	switch strings.ToLower(settings.MotionPreference) {
	case "off", "full":
		// TODO(mygo 1.0): ui.MotionFull is not in 1.0: see docs/ui/migration.md
		motion = ui.MotionFull
	case "on", "reduced", "reduce":
		// TODO(mygo 1.0): ui.MotionReduced is not in 1.0: see docs/ui/migration.md
		motion = ui.MotionReduced
	}
	if settings.ReduceMotion || settings.PauseInBackground && a.win != nil && !a.win.IsFocused() {
		motion = ui.MotionReduced
	}
	// A wheel's notch scrolls the view at once, as the reference does: its
	// list takes the notch's distance in the frame that receives it. A glide
	// spent a frame rebuilding the whole conversation for each step of the
	// travel, so the setting below no longer asks for one.
	// TODO(mygo 1.0): c.SetMotionPreferences is not in 1.0's *ui.Context
	// TODO(mygo 1.0): ui.MotionPreferences is not in 1.0: see docs/ui/migration.md
	c.SetMotionPreferences(&ui.MotionPreferences{Motion: motion, SmoothScrolling: false})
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
