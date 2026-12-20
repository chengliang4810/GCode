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
	return ui.Row().Style(style.Height(s.Height), style.Padding(s.PaddingY, s.PaddingX), style.Gap(s.Gap), style.Align(style.Center), style.BorderColor(border), style.BorderWidth(0, 0, s.BorderWidth, 0)).Children(func() {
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
