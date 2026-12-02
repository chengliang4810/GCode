package desktop

import (
	"image"
	"math"

	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

type transcriptTableImage struct {
	widths     []float32
	palette    design.Tokens
	theme      markdown.Theme
	extensions parser.Extensions
}

func (export transcriptTableImage) render(table transcriptTableData) *image.RGBA {
	const maxPixels = 24_000_000
	width := int(math.Ceil(float64(sumTableWidths(export.widths)))) + 2
	// Each row needs at least its vertical padding. Reject oversized inputs
	// before building a second copy of the table or allocating its bitmap.
	if width <= 2 || width > maxPixels/16 || len(table.rows) > maxPixels/width/16 {
		return nil
	}
	var frame ui.Handle
	var height float32
	body := markdown.Options{Theme: &export.theme, Extensions: export.extensions}
	headerTheme := export.theme
	headerTheme.Text, headerTheme.Strong, headerTheme.Link = export.palette.Muted, export.palette.Muted, export.palette.Muted
	header := markdown.Options{Theme: &headerTheme, Extensions: export.extensions}
	renderer := ui.NewTester(func(c *ui.Context) {
		height = frame.Bounds(c).H
		c.SetTheme(export.palette.UI())
		c.Root().Background(export.palette.Background).TextColor(export.palette.Text)
		ui.Column(c).Width(float32(width)).Shrink(0).Radius(12).Border(1, export.palette.Border).Clip().Bind(&frame).Children(func() {
			for i, cells := range table.rows {
				options := &body
				if i == 0 {
					options = &header
				}
				c.Key(i)
				drawTranscriptTableRow(c, cells, export.widths, table.align, i == 0, i == len(table.rows)-1, export.palette, options, false)
			}
		})
	}, width, 1)
	renderer.Frame()
	pixelsHigh := int(math.Ceil(float64(height)))
	if pixelsHigh <= 0 || pixelsHigh > maxPixels/width {
		return nil
	}
	renderer.SetSize(width, pixelsHigh)
	return renderer.Image()
}
