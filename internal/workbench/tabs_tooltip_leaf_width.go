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
	w := c.ShapeText(text, s.Of(s.Font(tabTooltipFontFamily()), s.FontSize(size), s.FontWeight(400),
		s.FontFeatures(design.ReferenceFontFeatures())), 0).Width
	if w > 0 && w <= maxWidth {
		// Source TextState rounds the shaped leaf width, before card padding
		// and border. It does not ceil the already laid-out card border box.
		return float32(math.Ceil(float64(w)))
	}
	return 0
}
