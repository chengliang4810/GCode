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
	// TODO(mygo 1.0): .MinHeight(s.ButtonHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(s.ButtonPaddingY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.ButtonRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .FontSize(design.TextSize(s.FontSize)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.ButtonBase().Style(style.MinHeight(s.ButtonHeight), style.Padding(s.ButtonPaddingY, s.ButtonPaddingX), style.Radius(s.ButtonRadius), style.FontSize(design.TextSize(s.FontSize)), style.Align(style.Center), style.Justify(style.Start))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.SurfaceHover)
	}
	return b
}

// PromptChoice creates a selectable list row used by palette-style choices.
// The caller owns the selected value and any action callback.
func PromptChoice(selected bool) ui.Element {
	// TODO(mygo 1.0): .Gap(design.Controls().ButtonGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	button := RowButton().Style(style.Gap(design.Controls().ButtonGap))
	if selected {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		button.Background(style.Palette.SurfaceHover)
	}
	return button
}

// TeamMemberRow keeps the wider content spacing used by team member rows.
// It is a semantic variant so the page does not own row appearance geometry.
func TeamMemberRow() ui.Element {
	// TODO(mygo 1.0): .Gap(design.Controls().TeamMemberGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return RowButton().Style(style.Gap(design.Controls().TeamMemberGap))
}
