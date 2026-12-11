package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TextInput creates a shared single-line input.
func TextInput(value *string) ui.Element {
	s := design.Controls()
	// TODO(mygo 1.0): .Height(max(s.InputHeight, design.TextSize(s.FontSize)*1.5+s.InputPaddingY*2)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .FontSize(design.TextSize(s.FontSize)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.InputRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(s.InputPaddingY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(s.BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.TextInput(value).Style(style.Height(max(s.InputHeight, design.TextSize(s.FontSize)*1.5+s.InputPaddingY*2)), style.FontSize(design.TextSize(s.FontSize)), style.Radius(s.InputRadius), style.Padding(s.InputPaddingY, s.InputPaddingX), style.BorderWidth(s.BorderWidth), style.BorderColor(style.Palette.
		Border))
}

// TextArea creates a shared multiline input. Its height belongs to page layout.
func TextArea(value *string) ui.Element {
	s := design.Controls()
	// TODO(mygo 1.0): .FontSize(design.TextSize(s.FontSize)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.InputRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(s.InputPaddingY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(s.BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.TextArea(value).Style(style.FontSize(design.TextSize(s.FontSize)), style.Radius(s.InputRadius), style.Padding(s.InputPaddingY, s.InputPaddingX), style.BorderWidth(s.BorderWidth), style.BorderColor(style.Palette.
		Border))
}

// ComposerTextArea sits inside a shared composer surface.
func ComposerTextArea(value *string) ui.Element {
	s := design.Controls()
	// TODO(mygo 1.0): .FontSize(design.TextSize(s.FontSize)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(s.InputPaddingY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.TextArea(value).Style(style.FontSize(design.TextSize(s.FontSize)), style.Padding(s.InputPaddingY, s.InputPaddingX), style.Background(style.Palette.
		Surface), style.BorderWidth(0), style.BorderColor(style.Palette.
		Border))
}
