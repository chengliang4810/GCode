package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ResourceListRow provides the common surface for a settings resource row.
// The caller supplies its contents and business actions in the current frame.
func ResourceListRow(border style.Color) ui.Element {
	s := design.ResourceListRow()
	return ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(s.Gap), style.Padding(s.PaddingY, s.PaddingX), style.BorderColor(border), style.BorderWidth(0, 0, s.BorderWidth, 0))
}
