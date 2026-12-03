package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

// Checkbox creates a shared checkbox with focus and selection states.
func Checkbox(c *ui.Context, checked *bool, label string) ui.Element {
	s, t := design.Controls(), c.Theme()
	row := ui.CheckboxBase(c, checked).Label(label).Gap(s.ButtonGap).
		FontSize(design.TextSize(c, s.FontSize)).FocusRing(false)
	on, focused, hovered := *checked, row.FocusVisible(), row.Hovered()
	size, radius := s.CheckboxSize, s.CheckboxRadius
	row.Children(func() {
		box := ui.Box(c).Size(size, size).Radius(radius).Shrink(0)
		if on {
			box.Background(t.Accent)
		} else {
			border := t.Border.Mix(t.Text, .25)
			if hovered {
				border = t.Accent
			}
			box.Background(t.Background).Border(s.BorderWidth, border)
		}
		box.DrawOver(func(p *ui.Painter, r ui.Rect) {
			if on {
				path := (&ui.Path{}).MoveTo(r.X+r.W*.22, r.Y+r.H*.52).
					LineTo(r.X+r.W*.42, r.Y+r.H*.71).LineTo(r.X+r.W*.78, r.Y+r.H*.31)
				p.StrokePath(path, r.W/8, t.AccentText)
			}
			if focused {
				p.FocusRing(r, [4]float32{radius, radius, radius, radius})
			}
		})
		if label != "" {
			ui.Text(c, label)
		}
	})
	return row
}

// CheckboxOption creates a bordered checkbox for option groups.
func CheckboxOption(c *ui.Context, checked *bool, label string) ui.Element {
	s, t := design.Controls(), c.Theme()
	return Checkbox(c, checked, label).
		Padding(s.OptionPaddingY, s.OptionPaddingX).
		Radius(s.OptionRadius).Border(s.BorderWidth, t.Border).Background(t.Surface)
}
