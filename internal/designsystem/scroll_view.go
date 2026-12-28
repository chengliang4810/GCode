package designsystem

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// PageScrollViewport keeps the first paint independent of the scroll range,
// which MyGo publishes only after layout.
func PageScrollViewport(scroll *ui.ScrollState) ui.Element {
	viewport := ui.ScrollView().TrackScroll(scroll)
	edgeStretch(viewport, scroll)
	return viewport
}

// ScrollViewport fades only edges with content beyond them.
func ScrollViewport(scroll *ui.ScrollState) ui.Element {
	viewport := PageScrollViewport(scroll)
	size := viewport.Size()
	ui.Watch(func() [2]float32 {
		prefs := ui.Current().Preferences()
		height := size.Get().Height
		if height <= 0 || prefs.HighContrast || prefs.ReduceTransparency {
			return [2]float32{}
		}
		band := min(24, height/4)
		y := scroll.Y()
		return [2]float32{min(max(y, 0), band) / height, min(max(scroll.MaxY()-y, 0), band) / height}
	}, func(edges, _ [2]float32) {
		if edges == [2]float32{} {
			viewport.Mask()
			return
		}
		ink := style.RGB(0, 0, 0)
		stops := make([]ui.GradientStop, 0, 6)
		if top := edges[0]; top > 0 {
			stops = append(stops, ui.GradientStop{Color: style.Transparent, At: 0},
				ui.GradientStop{Color: ink.Alpha(.68), At: top / 2}, ui.GradientStop{Color: ink, At: top})
		} else {
			stops = append(stops, ui.GradientStop{Color: ink, At: 0})
		}
		if bottom := edges[1]; bottom > 0 {
			stops = append(stops, ui.GradientStop{Color: ink, At: 1 - bottom},
				ui.GradientStop{Color: ink.Alpha(.68), At: 1 - bottom/2}, ui.GradientStop{Color: style.Transparent, At: 1})
		} else {
			stops = append(stops, ui.GradientStop{Color: ink, At: 1})
		}
		viewport.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 180, Stops: stops}})
	})
	return viewport
}

// Apply only the distance beyond a vertical limit. The native scroller still
// owns every event and the stored offset, including nested scrolling.
func edgeStretch(view ui.Element, scroll *ui.ScrollState) {
	if mountedPreferences().ReduceMotion {
		return
	}
	size := view.Size()
	pull := ui.NewAnimated(0, ui.Animation{Duration: 235 * time.Millisecond, Ease: ui.EaseOut})
	view.Style(style.Dynamic(func() style.Attr {
		amount := pull.Get()
		if amount == 0 {
			return style.Of()
		}
		extent := max(1, size.Get().Height)
		stretch := max(amount, -amount)
		return style.Pose(style.Transform{ScaleY: 1 + stretch/extent, Y: -amount / 2})
	}))
	view.OnScroll(func(event ui.ScrollEvent) bool {
		if !event.Precise || event.Momentum || event.Mods != 0 || event.DY == 0 || ui.Current().Preferences().ReduceMotion {
			return false
		}
		height := size.Peek().Height
		limit := scroll.MaxY()
		if height <= 0 || limit <= 0 {
			return false
		}
		target := scroll.Y() + event.DY
		extra := target - min(limit, max(0, target))
		if extra != 0 {
			cap := min(float32(6), height*.022)
			pull.Jump(ui.Rubberband(pull.Peek()+extra, 0, 0, cap))
		}
		pull.Set(0)
		return false
	})
}
