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
	// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
	var frame ui.Handle
	var height float32
	body := markdown.Options{Theme: &export.theme, Extensions: export.extensions}
	headerTheme := export.theme
	headerTheme.Text, headerTheme.Strong, headerTheme.Link = export.palette.Muted, export.palette.Muted, export.palette.Muted
	header := markdown.Options{Theme: &headerTheme, Extensions: export.extensions}
	renderer := ui.NewTester(func() {
		c := ui.Current()
		height = frame.Bounds().H
		c.SetTheme(export.palette.UI())
		// TODO(mygo 1.0): .Background(export.palette.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(export.palette.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		c.Root().Style(s.Background(export.palette.Background), s.TextColor(export.palette.Text))
		// TODO(mygo 1.0): .Width(float32(width)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(export.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		ui.Column().Style(s.Width(float32(width)), s.NoShrink(true), s.Radius(12), s.BorderWidth(1), s.BorderColor(export.palette.Border), s.Overflow(s.Clip)).Bind(&frame).Children(func() {
			for i, cells := range table.rows {
				options := &body
				if i == 0 {
					options = &header
				}
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				c.Key(i)
				drawTranscriptTableRow(cells, export.widths, table.align, i == 0, i == len(table.rows)-1, export.palette, options, false)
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
