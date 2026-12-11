package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TextInput creates a shared single-line input.
func TextInput(value *string) *ui.TextInputElement {
	text := ui.NewSignal(*value)
	return TextInputSignal(text).OnChange(func() { *value = text.Peek() })
}

// TextInputSignal binds the shared single-line input to a reactive value.
func TextInputSignal(value *ui.Signal[string]) *ui.TextInputElement {
	tokens := design.Controls()
	input := ui.TextInput(value)
	input.Style(
		style.Height(func() float32 {
			return max(tokens.InputHeight, design.TextSize(tokens.FontSize)*1.5+tokens.InputPaddingY*2)
		}),
		style.FontSize(func() float32 { return design.TextSize(tokens.FontSize) }),
		style.Radius(tokens.InputRadius), style.Padding(tokens.InputPaddingY, tokens.InputPaddingX),
		style.BorderWidth(tokens.BorderWidth), style.BorderColor(style.Palette.Border),
	)
	return input
}

// TextArea creates a shared multiline input. Its height belongs to page layout.
func TextArea(value *string) *ui.TextAreaElement {
	text := ui.NewSignal(*value)
	return TextAreaSignal(text).OnChange(func() { *value = text.Peek() })
}

// TextAreaSignal binds the shared multiline input to a reactive value.
func TextAreaSignal(value *ui.Signal[string]) *ui.TextAreaElement {
	tokens := design.Controls()
	input := textArea(value)
	input.Style(style.Radius(tokens.InputRadius), style.BorderWidth(tokens.BorderWidth), style.BorderColor(style.Palette.Border))
	return input
}

// ComposerTextArea sits inside a shared composer surface.
func ComposerTextArea(value *string) *ui.TextAreaElement {
	text := ui.NewSignal(*value)
	return ComposerTextAreaSignal(text).OnChange(func() { *value = text.Peek() })
}

// ComposerTextAreaSignal binds the composer field directly to a signal.
func ComposerTextAreaSignal(text *ui.Signal[string]) *ui.TextAreaElement {
	input := textArea(text)
	input.Style(style.Background(style.Palette.Surface), style.BorderWidth(0))
	return input
}

func textArea(value *ui.Signal[string]) *ui.TextAreaElement {
	tokens := design.Controls()
	input := ui.TextArea(value)
	input.Style(style.FontSize(func() float32 { return design.TextSize(tokens.FontSize) }), style.Padding(tokens.InputPaddingY, tokens.InputPaddingX))
	return input
}
