package designsystem

import (
	"gcode/internal/assets"
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SearchHeader provides the shared search row used by palette-style dialogs.
// The caller supplies input and optional trailing content in the current frame.
func SearchHeader(border, iconColor style.Color, content func()) ui.Element {
	s := design.SearchHeader()
	// TODO(mygo 1.0): .Height(s.Height) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(s.PaddingY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(s.Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .BorderWidth(s.BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Style(style.Height(s.Height), style.Padding(s.PaddingY, s.PaddingX), style.Gap(s.Gap), style.Align(style.Center), style.BorderColor(border), style.BorderWidth(0, 0, s.BorderWidth, 0)).Children(func() {
		// TODO(mygo 1.0): .Size(s.IconSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(assets.Icon("palette-search")).Style(style.Width(s.IconSize), style.Height(s.IconSize), style.TextColor(iconColor))
		content()
	})
}

// SearchInput is the undecorated input inside a SearchHeader.
func SearchInput(value *string) *ui.TextInputElement {
	text := ui.NewSignal(*value)
	return SearchSignalInput(text).OnChange(func() { *value = text.Peek() })
}

// SearchSignalInput binds a shared search query directly to the control.
func SearchSignalInput(text *ui.Signal[string]) *ui.TextInputElement {
	input := ui.TextInputBase(text)
	input.Style(style.Grow(1), style.MinWidth(0), style.FontSize(func() float32 { return design.TextSize(design.TextBase) }))
	return input
}
