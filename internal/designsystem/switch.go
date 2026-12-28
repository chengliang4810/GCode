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
	tokens := design.Controls()
	on := ui.NewSignal(*value)
	b := ui.SwitchBase(on).Style(style.Width(tokens.SwitchWidth), style.Height(tokens.SwitchHeight)).
		Label(label).Disabled(disabled).OnChange(func() {
		*value = on.Peek()
		if change != nil {
			change(*value)
		}
	})
	target := func() float32 {
		if on.Get() {
			return 1
		}
		return 0
	}
	positionValue := target
	if !appearance.ReduceMotion {
		animated := ui.AnimateTo(target, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.CubicBezier(.25, .1, .2, 1)})
		positionValue = animated.Get
	}
	ui.Effect(func() { positionValue(); b.Repaint() })
	frost, palette := appearance.Frosted, appearance.Palette
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		position := ui.Untrack(positionValue)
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
		x, y, w, h := switchThumb(position)
		thumb := style.Hex("#ffffff").Alpha(.94).Over(palette.Shell)
		thumbLight, thumbShade := thumb, thumb
		if frost {
			thumbLight = style.Hex("#ffffff").Alpha(.12).Over(thumb)
			thumbShade = style.Hex("#000000").Alpha(.07).Over(thumb)
		}
		thumbRect := rect(x, y, w, h)
		p.FillGradient(thumbRect, ui.LinearGradient{From: thumbLight, To: thumbShade, Angle: 180}, h*sy/2)
		p.Border(thumbRect, style.Hex("#000000").Alpha(.1).Over(thumb), 1, h*sy/2)
		if frost && position > 0 {
			p.Fill(rect(x+(w-9.6)/2, y+1.6, 9.6, 1), style.Hex("#ffffff").Alpha(.45*position).Over(thumbLight), .5*sy)
		}
	})
	return b
}

// Preserve area and both resting poses. The centre follows a shallow arc.
func switchThumb(position float32) (x, y, width, height float32) {
	t := max(0, min(position, 1))
	travel := 4 * t * (1 - t)
	width = 24 + 1.8*travel
	height = 17.6 * 24 / width
	return 13.6 + 17.6*t - width/2, 14.4 - .65*travel - height/2, width, height
}
