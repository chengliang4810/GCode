package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Checkbox creates a shared checkbox with focus and selection states.
func Checkbox(checked *bool, label string) ui.Element {
	value := ui.NewSignal(*checked)
	return CheckboxSignal(value, label).OnChange(func() { *checked = value.Peek() })
}

// CheckboxSignal binds a shared checkbox to reactive state.
func CheckboxSignal(value *ui.Signal[bool], label string) ui.Element {
	c := ui.Current()
	tokens := design.Controls()
	row := ui.CheckboxBase(value).Label(label).FocusRing(false).Group().
		Style(style.Gap(tokens.ButtonGap), style.FontSize(func() float32 { return design.TextSize(tokens.FontSize) }))
	size, radius := tokens.CheckboxSize, tokens.CheckboxRadius
	row.Children(func() {
		box := ui.Box().Style(
			ControlFeedback(),
			style.Width(size), style.Height(size), style.Radius(radius), style.NoShrink(true),
			style.BorderWidth(tokens.BorderWidth),
			style.BorderColor(func() style.Color {
				theme := c.Theme()
				return theme.Border.Mix(theme.Text, .25)
			}),
			style.Background(style.Palette.Background),
			style.GroupHover(style.BorderColor(style.Palette.Accent)),
			style.When(value, style.Background(style.Palette.Accent), style.BorderColor(style.Transparent),
				style.GroupHover(style.BorderColor(style.Transparent))),
		)
		box.DrawOver(func(p *ui.Painter, r ui.Rect) {
			if value.Peek() {
				path := (&ui.Path{}).MoveTo(r.X+r.W*.22, r.Y+r.H*.52).
					LineTo(r.X+r.W*.42, r.Y+r.H*.71).LineTo(r.X+r.W*.78, r.Y+r.H*.31)
				p.StrokePath(path, r.W/8, style.Palette.AccentText)
			}
			if row.FocusVisible() {
				p.FocusRing(r, radius)
			}
		})
		ui.Effect(func() {
			value.Get()
			row.FocusVisible()
			box.Repaint()
		})
		if label != "" {
			ui.Text(label)
		}
	})
	return row
}

// CheckboxOption creates a bordered checkbox for option groups.
func CheckboxOption(checked *bool, label string) ui.Element {
	value := ui.NewSignal(*checked)
	return CheckboxOptionSignal(value, label).OnChange(func() { *checked = value.Peek() })
}

// CheckboxOptionSignal binds a bordered checkbox to reactive state.
func CheckboxOptionSignal(value *ui.Signal[bool], label string) ui.Element {
	tokens := design.Controls()
	return CheckboxSignal(value, label).Style(
		ControlFeedback(),
		style.Padding(tokens.OptionPaddingY, tokens.OptionPaddingX), style.Radius(tokens.OptionRadius),
		style.BorderWidth(tokens.BorderWidth), style.BorderColor(style.Palette.Border),
		style.Background(style.Palette.Surface),
		style.Hover(style.Background(style.Palette.SurfaceHover)),
		style.When(value, style.BorderColor(style.Palette.Accent)),
	)
}
