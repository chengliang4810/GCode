package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// RowButton creates the shared button surface used by list and resource rows.
// Callers own the row contents, label, layout and action.
func RowButton() ui.Element {
	s := design.Controls()
	return ui.ButtonBase().Style(style.MinHeight(s.ButtonHeight), style.Padding(s.ButtonPaddingY, s.ButtonPaddingX), style.Radius(s.ButtonRadius), style.FontSize(func() float32 { return design.TextSize(s.FontSize) }), style.Align(style.Center), style.Justify(style.Start), style.Hover(style.Background(style.Palette.SurfaceHover)))
}

// PromptChoice creates a selectable list row used by palette-style choices.
// The caller owns the selected value and any action callback.
func PromptChoice(selected bool) ui.Element {
	return RowButton().Style(style.Gap(design.Controls().ButtonGap), style.When(selected, style.Background(style.Palette.SurfaceHover)))
}

// TeamMemberRow keeps the wider content spacing used by team member rows.
// It is a semantic variant so the page does not own row appearance geometry.
func TeamMemberRow() ui.Element {
	return RowButton().Style(style.Gap(design.Controls().TeamMemberGap))
}
