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
	// TODO(mygo 1.0): .Gap(s.Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(s.PaddingY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .BorderWidth(s.BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(s.Gap), style.Padding(s.PaddingY, s.PaddingX), style.BorderColor(border), style.BorderWidth(0, 0, s.BorderWidth, 0))
}
