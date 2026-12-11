package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Checkbox creates a shared checkbox with focus and selection states.
func Checkbox(checked *bool, label string) ui.Element {
	c := ui.Current()
	s, t := design.Controls(), c.Theme()
	// TODO(mygo 1.0): .Gap(s.ButtonGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .FontSize(design.TextSize(s.FontSize)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.CheckboxBase(checked).Label(label).Style(style.Gap(s.ButtonGap), style.FontSize(design.TextSize(s.FontSize))).FocusRing(false)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	on, focused, hovered := *checked, row.FocusVisible(), row.Hovered()
	size, radius := s.CheckboxSize, s.CheckboxRadius
	row.Children(func() {
		// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Radius(radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		box := ui.Box().Style(style.Width(size), style.Height(size), style.Radius(radius), style.NoShrink(true))
		if on {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			box.Background(style.Palette.Accent)
		} else {
			border := t.Border.Mix(t.Text, .25)
			if hovered {
				border = style.Palette.Accent
			}
			// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			box.Background(style.Palette.Background).Border(s.BorderWidth, border)
		}
		box.DrawOver(func(p *ui.Painter, r ui.Rect) {
			if on {
				path := (&ui.Path{}).MoveTo(r.X+r.W*.22, r.Y+r.H*.52).
					LineTo(r.X+r.W*.42, r.Y+r.H*.71).LineTo(r.X+r.W*.78, r.Y+r.H*.31)
				p.StrokePath(path, r.W/8, style.Palette.AccentText)
			}
			if focused {
				// TODO(mygo 1.0): p.FocusRing takes one radius in 1.0, not four: p.FocusRing(r, radius) (was [4]float32{radius, radius, radius, radius})
				p.FocusRing(r, [4]float32{radius, radius, radius, radius})
			}
		})
		if label != "" {
			ui.Text(label)
		}
	})
	return row
}

// CheckboxOption creates a bordered checkbox for option groups.
func CheckboxOption(checked *bool, label string) ui.Element {
	c := ui.Current()
	s, t := design.Controls(), c.Theme()
	// TODO(mygo 1.0): .Padding(s.OptionPaddingY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.OptionRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(s.BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return Checkbox(checked, label).
		Style(style.Padding(s.OptionPaddingY, s.OptionPaddingX), style.Radius(s.OptionRadius), style.BorderWidth(s.BorderWidth), style.BorderColor(style.Palette.
			Border), style.Background(style.Palette.
			Surface))
}
