package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

// RowButton creates the shared button surface used by list and resource rows.
// Callers own the row contents, label, layout and action.
func RowButton(c *ui.Context) ui.Element {
	s := design.Controls()
	b := ui.ButtonBase(c).MinHeight(s.ButtonHeight).
		Padding(s.ButtonPaddingY, s.ButtonPaddingX).
		Radius(s.ButtonRadius).FontSize(design.TextSize(c, s.FontSize)).
		AlignItems(ui.Center).Justify(ui.Start)
	if b.Hovered() {
		b.Background(c.Theme().SurfaceHover)
	}
	return b
}

// PromptChoice creates a selectable list row used by palette-style choices.
// The caller owns the selected value and any action callback.
func PromptChoice(c *ui.Context, selected bool) ui.Element {
	button := RowButton(c).Gap(design.Controls().ButtonGap)
	if selected {
		button.Background(c.Theme().SurfaceHover)
	}
	return button
}

// TeamMemberRow keeps the wider content spacing used by team member rows.
// It is a semantic variant so the page does not own row appearance geometry.
func TeamMemberRow(c *ui.Context) ui.Element {
	return RowButton(c).Gap(design.Controls().TeamMemberGap)
}
