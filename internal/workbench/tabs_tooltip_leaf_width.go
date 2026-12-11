package workbench

import (
	"math"
	"strings"

	"gcode/internal/design"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func tabTooltipLeafMinWidth(text string, size, maxWidth float32) float32 {
	// MeasureText has no element RTL/line-height parameters. Limit this
	// candidate to an unwrapped paragraph in the window's LTR context;
	// multiline and constrained wrapping keep the existing native path.
	c := ui.Current()
	if c.Direction() != ui.LeftToRight || strings.ContainsAny(text, "\r\n") {
		return 0
	}
	// TODO(mygo 1.0): a ui.Span has no Lang in 1.0: set Lang on the RichText, which its runs take
	// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
	w, _ := c.MeasureText(0, ui.Span{
		Text: text,
		Lang: c.Locale(), Style: s.Of(s.Font(tabTooltipFontFamily()), s.FontSize(size), s.FontWeight(400),
			s.FontFeatures(design.ReferenceFontFeatures())),
	})
	if w > 0 && w <= maxWidth {
		// Source TextState rounds the shaped leaf width, before card padding
		// and border. It does not ceil the already laid-out card border box.
		return float32(math.Ceil(float64(w)))
	}
	return 0
}
