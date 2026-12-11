package desktop

import (
	"image"
	"math"

	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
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
	var frameSize ui.Reader[ui.Size]
	body := markdown.Options{Theme: &export.theme, Extensions: export.extensions}
	headerTheme := export.theme
	headerTheme.Text, headerTheme.Strong, headerTheme.Link = export.palette.Muted, export.palette.Muted, export.palette.Muted
	header := markdown.Options{Theme: &headerTheme, Extensions: export.extensions}
	renderer := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(export.palette.UI())
		c.Root().Style(s.Background(export.palette.Background), s.TextColor(export.palette.Text))
		frame := ui.Column().Style(s.Width(float32(width)), s.NoShrink(true), s.Radius(12), s.BorderWidth(1), s.BorderColor(export.palette.Border), s.Overflow(s.Clip))
		frameSize = frame.Size()
		frame.Children(func() {
			for i, cells := range table.rows {
				options := &body
				if i == 0 {
					options = &header
				}
				drawTranscriptTableRow(cells, export.widths, table.align, i == 0, i == len(table.rows)-1, export.palette, options, false).Key(i)
			}
		})
	}, float32(width), 1)
	defer renderer.Close()
	renderer.Frame()
	pixelsHigh := int(math.Ceil(float64(frameSize.Get().Height)))
	if pixelsHigh <= 0 || pixelsHigh > maxPixels/width {
		return nil
	}
	renderer.Resize(float32(width), float32(pixelsHigh))
	return renderer.Image()
}
