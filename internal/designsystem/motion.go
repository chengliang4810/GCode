package designsystem

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const DialogEnterDuration = 210 * time.Millisecond

var (
	easeOut           = ui.CubicBezier(.16, 1, .3, 1)
	controlTransition = ui.Transition{
		Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: easeOut},
		Colors:    true, Shadow: true,
	}
	popoverTransition = ui.Transition{
		Animation:    ui.Animation{Duration: 160 * time.Millisecond, Ease: easeOut},
		ExitDuration: 100 * time.Millisecond, ExitEase: ui.EaseOut,
		Opacity: true,
	}
	dialogTransition = ui.Transition{
		Animation:    ui.Animation{Duration: DialogEnterDuration, Ease: ui.CubicBezier(.165, .84, .44, 1)},
		ExitDuration: 130 * time.Millisecond, ExitEase: ui.EaseOut,
		Pose: true, Opacity: true,
	}
)

// Transitions and materials are chosen when the control is mounted. A
// preference change must not remount an open form or restart its animation.
func mountedPreferences() ui.Preferences {
	return ui.Untrack(ui.Current().Preferences)
}

// ControlFeedback changes only paint. Hit targets and text metrics stay fixed.
func ControlFeedback() style.Attr {
	if mountedPreferences().ReduceMotion {
		return style.Of()
	}
	return ui.Animate(&controlTransition)
}

// Reveal the panel from the trigger's nearest point. The layout and hit
// area stay put even when the menu flips or a search field gets focus.
func PopupMotion(panel, anchor ui.Element) {
	if mountedPreferences().ReduceMotion {
		return
	}
	panel.Style(ui.Animate(&popoverTransition), style.Enter(style.Opacity(.65)), style.Exit(style.Opacity(0)))
	from := anchor.Bounds().Center()
	radialReveal(panel, from, ui.Animation{Duration: popoverTransition.Animation.Duration, Ease: easeOut})
}

func menuMotion() style.Attr {
	if mountedPreferences().ReduceMotion {
		return style.Of()
	}
	t := popoverTransition
	t.Pose = true
	return style.Of(ui.Animate(&t), style.Enter(style.Opacity(.65), style.Scale(.965)), style.Exit(style.Opacity(0), style.Scale(.985)))
}

// The card stays in place while the panel grows from its painted bounds.
// Only the panel transforms, so reordering never moves a card's hit target.
func expandCard(panel ui.Element, from ui.Rect) {
	size, window := panel.Size(), ui.Current().Size()
	progress := ui.NewAnimated(0, ui.Animation{Duration: DialogEnterDuration, Ease: ui.CubicBezier(.23, .87, .36, 1)})
	progress.Set(1)
	panel.Style(ui.Animate(&popoverTransition), style.Enter(style.Opacity(.6)), style.Exit(style.Opacity(0)), style.Dynamic(func() style.Attr {
		remaining := 1 - progress.Get()
		if remaining <= 0 {
			return style.Of()
		}
		viewport, dialog := window.Get(), size.Get()
		if dialog.Width <= 0 || dialog.Height <= 0 {
			return style.Of()
		}
		center := from.Center()
		return style.Pose(style.Transform{X: (center.X - viewport.Width/2) * remaining, Y: (center.Y - viewport.Height/2) * remaining,
			ScaleX: 1 + (from.W/dialog.Width-1)*remaining, ScaleY: 1 + (from.H/dialog.Height-1)*remaining})
	}))
}

// ToastMotion moves the stack without taking space in the underlying page.
func ToastMotion() style.Attr {
	if mountedPreferences().ReduceMotion {
		return style.Of()
	}
	return style.Of(ui.Animate(&ui.Transition{
		Animation:    ui.Animation{Duration: 180 * time.Millisecond, Ease: easeOut},
		ExitDuration: 120 * time.Millisecond, Position: true, Pose: true, Opacity: true,
	}), style.Enter(style.Y(-6), style.Opacity(0)), style.Exit(style.Y(-4), style.Opacity(0)))
}

// DialogMotion is applied to the panel. MyGo fades its backdrop with it.
func DialogMotion() style.Attr {
	if mountedPreferences().ReduceMotion {
		return style.Of()
	}
	return style.Of(ui.Animate(&dialogTransition),
		style.Enter(style.Pose(style.Transform{Scale: .975, Y: 8}), style.Opacity(.78)),
		style.Exit(style.Pose(style.Transform{Scale: .985, Y: 4}), style.Opacity(0)))
}
