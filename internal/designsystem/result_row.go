package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ResultRowVariant selects the semantic radius used by result lists.
type ResultRowVariant uint8

const (
	CommandPaletteResultRow ResultRowVariant = iota
	ProjectPickerResultRow
)

// ResultRow creates a shared result-list button. A non-positive height uses
// the standard row height; command results may pass their measured height for
// session rows. Selection and hover colors are supplied by the active palette.
func ResultRow(variant ResultRowVariant, height float32, selected bool, selectedColor, hoverColor style.Color) ui.Element {
	s := design.ResultRow()
	height = max(height, s.Height, design.TextSize(design.TextBase)*1.5+2*s.PaddingY)
	radius := s.CommandRadius
	if variant == ProjectPickerResultRow {
		radius = s.ProjectRadius
	}
	// TODO(mygo 1.0): .Padding(s.PaddingY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(s.Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.ButtonBase().Style(style.Width(style.Fill), style.MinWidth(0), style.Height(height), style.Padding(s.PaddingY, s.PaddingX), style.Gap(s.Gap), style.Radius(radius), style.Align(style.Center), style.Justify(style.Start))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if selected {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(selectedColor)
	} else if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(hoverColor)
	}
	return b
}
