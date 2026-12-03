package designsystem

import (
	"gcode/internal/assets"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

// SearchHeader provides the shared search row used by palette-style dialogs.
// The caller supplies input and optional trailing content in the current frame.
func SearchHeader(c *ui.Context, border, iconColor ui.Color, content func()) ui.Element {
	s := design.SearchHeader()
	return ui.Row(c).Height(s.Height).Padding(s.PaddingY, s.PaddingX).Gap(s.Gap).AlignItems(ui.Center).
		BorderWidth(0, 0, s.BorderWidth, 0).BorderColor(border).Children(func() {
		ui.Icon(c, assets.Icon("palette-search")).Size(s.IconSize, s.IconSize).TextColor(iconColor)
		content()
	})
}

// SearchInput is the undecorated input inside a SearchHeader.
func SearchInput(c *ui.Context, value *string) ui.Element {
	return ui.TextInputBase(c, value).Grow(1).MinWidth(0).FontSize(design.TextSize(c, design.TextBase))
}
