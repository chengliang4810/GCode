package designsystem

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const themeRevealTime = 360 * time.Millisecond

// ChildExit only retains the outgoing shell for an explicit appearance change.
// Exiting nodes have no input or focus and take no layout space.
func ThemeHost(root ui.Element, revealing func() bool) {
	root.ChildExit(s.Dynamic(func() s.Attr {
		if revealing() {
			return s.Opacity(.99)
		}
		return s.Of()
	}))
}

func ThemeSurface(shell ui.Element, trigger *ui.Point) {
	if mountedPreferences().ReduceMotion {
		return
	}
	shell.Style(ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: themeRevealTime}, Opacity: true,
	}), s.Exit(s.Opacity(1)))
	if trigger != nil {
		radialReveal(shell, *trigger, ui.Animation{Duration: themeRevealTime, Ease: ui.EaseInOut})
	}
}

func radialReveal(shell ui.Element, origin ui.Point, animation ui.Animation) {
	size := shell.Size()
	progress := ui.NewAnimated(0, animation)
	progress.Set(1)
	ui.Effect(func() {
		t := progress.Get()
		if t >= 1 {
			shell.Mask()
			return
		}
		if bounds := size.Get(); bounds.Width <= 0 || bounds.Height <= 0 {
			shell.Mask(ui.Mask{Image: ui.LinearGradient{Stops: []ui.GradientStop{
				{Color: s.Transparent}, {At: 1, Color: s.Transparent},
			}}})
			return
		}
		r := shell.Bounds()
		if r.W <= 0 || r.H <= 0 {
			return
		}
		center := ui.Point{X: max(.0001, min(1, (origin.X-r.X)/r.W)), Y: max(.0001, min(1, (origin.Y-r.Y)/r.H))}
		shell.Mask(ui.Mask{Image: ui.RadialGradient{Center: center, Stops: []ui.GradientStop{
			{At: t, Color: s.RGB(0, 0, 0)}, {At: min(t+.012, 1), Color: s.Transparent},
		}}})
	})
}
