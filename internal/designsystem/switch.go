package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"time"
)

// SwitchAppearance carries the resolved theme and motion preferences for a switch.
type SwitchAppearance struct {
	Palette      design.Tokens
	ReduceMotion bool
	Frosted      bool
}

// Switch creates a shared toggle. The caller owns its value and persistence.
func Switch(value *bool, label string, disabled bool, change func(bool), appearance SwitchAppearance) ui.Element {
	s := design.Controls()
	// TODO(mygo 1.0): .Size(s.SwitchWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.SwitchBase(value).Style(style.Width(s.SwitchWidth), style.Height(s.SwitchHeight)).
		Label(label).Disabled(disabled).OnClick(func() {
		if change != nil {
			change(*value)
		}
	})
	position := float32(0)
	if *value {
		position = 1
	}
	// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.NewAnimated) or animate the element's style with ui.Animate(…) (see docs/ui/migration.md#animation)
	position = b.AnimateWith("switch-travel", position, 180*time.Millisecond,
		func(v float32) float32 { return 1 - (1-v)*(1-v)*(1-v) })
	if appearance.ReduceMotion {
		position = 0
		if *value {
			position = 1
		}
	}
	frost, palette := appearance.Frosted, appearance.Palette
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		// Normalized geometry preserves the existing settings switch shape
		// when shared dimensions or UI font size change.
		sx, sy := r.W/44.8, r.H/28.8
		rect := func(x, y, w, h float32) ui.Rect {
			return ui.Rect{X: r.X + x*sx, Y: r.Y + y*sy, W: w * sx, H: h * sy}
		}
		track := rect(0, 4, 44.8, 20.8)
		ink, coverage := style.Hex("#000000"), float32(.1)
		if palette.Dark {
			ink, coverage = style.Hex("#ffffff"), .18
		}
		if frost {
			coverage = .12
			if palette.Dark {
				coverage = .22
			}
		}
		off := ink.Alpha(coverage).Over(palette.Shell)
		on := palette.AccentStrong
		if palette.Dark {
			on = style.Hex("#000000").Alpha(.14).Over(on)
		}
		color := off.Mix(on, position)
		light, shade := color, color
		if frost {
			light = style.Hex("#ffffff").Alpha(.07).Over(color)
			shade = style.Hex("#000000").Alpha(.09).Over(color)
		}
		p.FillGradient(track, ui.LinearGradient{From: light, To: shade, Angle: 180}, 10.4*sy)
		rim := palette.Border.Over(color).Mix(style.Hex("#ffffff").Alpha(.16).Over(color), position)
		p.Border(track, rim, 1, 10.4*sy)
		p.Fill(rect(9, 10.8, 1.2, 7.2), style.Hex("#ffffff").Alpha(.96*position), .6*sy)
		p.Border(rect(31.6, 10.8, 7.2, 7.2), style.Hex("#ffffff").Alpha(.92*(1-position)), 1, 3.6*sy)
		x := float32(1.6) + 17.6*position
		thumb := style.Hex("#ffffff").Alpha(.94).Over(palette.Shell)
		thumbLight, thumbShade := thumb, thumb
		if frost {
			thumbLight = style.Hex("#ffffff").Alpha(.12).Over(thumb)
			thumbShade = style.Hex("#000000").Alpha(.07).Over(thumb)
		}
		thumbRect := rect(x, 5.6, 24, 17.6)
		p.FillGradient(thumbRect, ui.LinearGradient{From: thumbLight, To: thumbShade, Angle: 180}, 8.8*sy)
		p.Border(thumbRect, style.Hex("#000000").Alpha(.1).Over(thumb), 1, 8.8*sy)
		if frost && position > 0 {
			p.Fill(rect(x+7.2, 7.2, 9.6, 1), style.Hex("#ffffff").Alpha(.45*position).Over(thumbLight), .5*sy)
		}
	})
	return b
}
