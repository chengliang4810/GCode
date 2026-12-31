package designsystem

import (
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type ContextSegment struct {
	Tokens int
	Color  s.Color
}

func ContextColors(dark bool) [7]s.Color {
	hex := [7]string{"#2a78d6", "#eb6834", "#1baf7a", "#eda100", "#7e8792", "#a3aab3", "#c5cad1"}
	if dark {
		hex = [7]string{"#3987e5", "#d95926", "#199e70", "#c98500", "#8a939e", "#69727d", "#4f5761"}
	}
	var colors [7]s.Color
	for i, v := range hex {
		colors[i] = s.Hex(v)
	}
	return colors
}

// Tiny sources keep a three-pixel swatch. Only the numeric reading is exact.
func ContextMeter(palette design.Tokens, fraction, reserve float64, segments []ContextSegment, tooltip string) ui.Element {
	return ui.Box().Style(s.Width(s.Fill), s.Height(6), s.NoShrink(true), s.Radius(3), s.Background(palette.Faint.Alpha(.12)), s.Overflow(s.Clip)).Tooltip(tooltip).Draw(func(p *ui.Painter, r ui.Rect) {
		if fraction <= 0 {
			return
		}
		filled := r.W * float32(min(1, fraction))
		sum := 0
		for _, part := range segments {
			sum += part.Tokens
		}
		if sum == 0 {
			r.W = filled
			p.Fill(r, palette.Accent, 3)
			return
		}
		x := r.X
		for _, part := range segments {
			w := max(float32(3), filled*float32(part.Tokens)/float32(sum))
			p.Fill(ui.Rect{X: x, Y: r.Y, W: w, H: r.H}, part.Color, 0)
			x += w + 1
		}
		if reserve > 0 {
			width := min(r.X+r.W-x, max(float32(3), float32(reserve)*r.W))
			for offset := float32(-r.H); offset < width; offset += 4 {
				lo, hi := max(float32(0), offset), min(width, offset+r.H)
				if hi > lo {
					p.Line(x+lo, r.Y+r.H-(lo-offset), x+hi, r.Y+r.H-(hi-offset), 2, palette.Faint.Alpha(.42))
				}
			}
		}
	})
}
