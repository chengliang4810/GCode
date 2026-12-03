package designsystem

import (
	"gcode/internal/design"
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
func Switch(c *ui.Context, value *bool, label string, disabled bool, change func(bool), appearance SwitchAppearance) ui.Element {
	s := design.Controls()
	b := ui.SwitchBase(c, value).Size(s.SwitchWidth, s.SwitchHeight).
		Label(label).Disabled(disabled).OnClick(func() {
		if change != nil {
			change(*value)
		}
	})
	position := float32(0)
	if *value {
		position = 1
	}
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
		ink, coverage := ui.Hex("#000000"), float32(.1)
		if palette.Dark {
			ink, coverage = ui.Hex("#ffffff"), .18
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
			on = ui.Hex("#000000").Alpha(.14).Over(on)
		}
		color := off.Mix(on, position)
		light, shade := color, color
		if frost {
			light = ui.Hex("#ffffff").Alpha(.07).Over(color)
			shade = ui.Hex("#000000").Alpha(.09).Over(color)
		}
		p.FillGradient(track, ui.LinearGradient{From: light, To: shade, Angle: 180}, 10.4*sy)
		rim := palette.Border.Over(color).Mix(ui.Hex("#ffffff").Alpha(.16).Over(color), position)
		p.Stroke(track, rim, 10.4*sy, 1)
		p.Fill(rect(9, 10.8, 1.2, 7.2), ui.Hex("#ffffff").Alpha(.96*position), .6*sy)
		p.Stroke(rect(31.6, 10.8, 7.2, 7.2), ui.Hex("#ffffff").Alpha(.92*(1-position)), 3.6*sy, 1)
		x := float32(1.6) + 17.6*position
		thumb := ui.Hex("#ffffff").Alpha(.94).Over(palette.Shell)
		thumbLight, thumbShade := thumb, thumb
		if frost {
			thumbLight = ui.Hex("#ffffff").Alpha(.12).Over(thumb)
			thumbShade = ui.Hex("#000000").Alpha(.07).Over(thumb)
		}
		thumbRect := rect(x, 5.6, 24, 17.6)
		p.FillGradient(thumbRect, ui.LinearGradient{From: thumbLight, To: thumbShade, Angle: 180}, 8.8*sy)
		p.Stroke(thumbRect, ui.Hex("#000000").Alpha(.1).Over(thumb), 8.8*sy, 1)
		if frost && position > 0 {
			p.Fill(rect(x+7.2, 7.2, 9.6, 1), ui.Hex("#ffffff").Alpha(.45*position).Over(thumbLight), .5*sy)
		}
	})
	return b
}
