package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

// ResourceListRow provides the common surface for a settings resource row.
// The caller supplies its contents and business actions in the current frame.
func ResourceListRow(c *ui.Context, border ui.Color) ui.Element {
	s := design.ResourceListRow()
	return ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(s.Gap).
		Padding(s.PaddingY, s.PaddingX).BorderWidth(0, 0, s.BorderWidth, 0).BorderColor(border)
}
