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
	rowHeight := func() float32 { return max(height, s.Height, design.TextSize(design.TextBase)*1.5+2*s.PaddingY) }
	radius := s.CommandRadius
	if variant == ProjectPickerResultRow {
		radius = s.ProjectRadius
	}
	b := ui.ButtonBase().Style(style.Width(style.Fill), style.MinWidth(0), style.Height(rowHeight), style.Padding(s.PaddingY, s.PaddingX), style.Gap(s.Gap), style.Radius(radius), style.Align(style.Center), style.Justify(style.Start))
	if selected {
		return b.Style(style.Background(selectedColor))
	}
	return b.Style(style.Hover(style.Background(hoverColor)))
}
