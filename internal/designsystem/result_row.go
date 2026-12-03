package designsystem

import (
	"gcode/internal/design"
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
func ResultRow(c *ui.Context, variant ResultRowVariant, height float32, selected bool, selectedColor, hoverColor ui.Color) ui.Element {
	s := design.ResultRow()
	height = max(height, s.Height, design.TextSize(c, design.TextBase)*1.5+2*s.PaddingY)
	radius := s.CommandRadius
	if variant == ProjectPickerResultRow {
		radius = s.ProjectRadius
	}
	b := ui.ButtonBase(c).FillWidth().MinWidth(0).Height(height).
		Padding(s.PaddingY, s.PaddingX).Gap(s.Gap).Radius(radius).
		AlignItems(ui.Center).Justify(ui.Start)
	if selected {
		b.Background(selectedColor)
	} else if b.Hovered() {
		b.Background(hoverColor)
	}
	return b
}
