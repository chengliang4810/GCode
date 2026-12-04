package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

// TextInput creates a shared single-line input.
func TextInput(c *ui.Context, value *string) ui.Element {
	s := design.Controls()
	return ui.TextInput(c, value).Height(max(s.InputHeight, design.TextSize(c, s.FontSize)*1.5+s.InputPaddingY*2)).
		FontSize(design.TextSize(c, s.FontSize)).Radius(s.InputRadius).
		Padding(s.InputPaddingY, s.InputPaddingX).
		Border(s.BorderWidth, c.Theme().Border)
}

// TextArea creates a shared multiline input. Its height belongs to page layout.
func TextArea(c *ui.Context, value *string) ui.Element {
	s := design.Controls()
	return ui.TextArea(c, value).FontSize(design.TextSize(c, s.FontSize)).Radius(s.InputRadius).
		Padding(s.InputPaddingY, s.InputPaddingX).
		Border(s.BorderWidth, c.Theme().Border)
}

// ComposerTextArea sits inside a shared composer surface.
func ComposerTextArea(c *ui.Context, value *string) ui.Element {
	s := design.Controls()
	return ui.TextArea(c, value).FontSize(design.TextSize(c, s.FontSize)).
		Padding(s.InputPaddingY, s.InputPaddingX).Background(c.Theme().Surface).Border(0, c.Theme().Border)
}
