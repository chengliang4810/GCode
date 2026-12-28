package designsystem

import (
	"time"

	"gcode/internal/design"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func MessageBubble(p design.Tokens, arriving bool) ui.Element {
	fill := style.RGBA(0, 0, 0, .04)
	if p.Dark {
		fill = style.RGBA(255, 255, 255, .08)
	}
	bubble := ui.Column().Style(style.MaxWidth(style.Percent(85)), style.Padding(10, 16),
		style.Radius(design.BubbleRadius), style.Background(fill), style.Gap(design.SpaceSM))
	if arriving {
		progress := ui.NewAnimated(0, ui.Animation{Duration: 180 * time.Millisecond, Ease: easeOut})
		progress.Set(1)
		bubble.Style(style.Y(func() float32 { return 6 * (1 - progress.Get()) }),
			ui.LiveOpacity(func() float32 { return .65 + .35*progress.Get() }))
	}
	return bubble
}

// FoldMessage removes the edge mask with the height limit, so expanding never
// dims the last line of code or an action underneath it.
func FoldMessage(body ui.Element, expanded *ui.Signal[bool]) {
	const height = float32(110)
	body.Style(style.When(func() bool { return !expanded.Get() }, style.MaxHeight(height)))
	size := body.Size()
	ui.Watch(func() bool {
		prefs := ui.Current().Preferences()
		return !prefs.HighContrast && !prefs.ReduceTransparency && !expanded.Get() && size.Get().Height >= height
	}, func(folded, _ bool) {
		if !folded {
			body.Mask()
			return
		}
		ink := style.RGB(0, 0, 0)
		body.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: ink, At: 0}, {Color: ink, At: .76}, {Color: ink.Alpha(.72), At: .88}, {Color: style.Transparent, At: 1},
		}}})
	})
}
