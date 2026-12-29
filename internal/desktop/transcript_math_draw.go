package desktop

import (
	"gcode/internal/mathrender"
	"github.com/caelyreth/untie/display"
	"github.com/caelyreth/untie/geometry"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func mathImage(formula *mathrender.Formula, scale float32, ink s.Color, label string) ui.Element {
	return ui.Box().Role(ui.RoleImage).Label(label).Baseline(formula.Origin.Y*scale).
		Style(s.Width(formula.Width*scale), s.Height(formula.Height*scale), s.NoShrink(true)).
		Draw(func(p *ui.Painter, r ui.Rect) {
			drawFormula(p, r, formula, scale, ink)
		})
}

// Paint only visible outlines. A long equation can span several screens
// without allocating a texture the width of the entire expression.
func drawFormula(p *ui.Painter, r ui.Rect, f *mathrender.Formula, scale float32, ink s.Color) {
	visible := p.Visible()
	x, y := r.X+f.Origin.X*scale, r.Y+f.Origin.Y*scale
	var path ui.Path
	for _, item := range f.Items {
		b := item.Bound
		rect := ui.Rect{X: x + b.X*scale, Y: y + b.Y*scale, W: b.Width * scale, H: b.Height * scale}
		if clipped := visible.Intersect(rect); clipped.W <= 0 || clipped.H <= 0 {
			continue
		}
		color := ink
		if item.Paint.HasExplicit {
			c := item.Paint.Explicit
			color = s.RGBA(c.R, c.G, c.B, float32(c.A)/255)
		}
		if item.Kind == display.ItemRule {
			p.Fill(rect, color, 0)
			continue
		}
		ox, oy, em := x+item.At.X*scale, y+item.At.Y*scale, item.Em*scale
		path.Reset()
		for _, part := range f.Paths[item.PathIndex].Segments {
			a, b, c := part.Points[0], part.Points[1], part.Points[2]
			switch part.Op {
			case geometry.SegMoveTo:
				path.MoveTo(ox+a.X*em, oy+a.Y*em)
			case geometry.SegLineTo:
				path.LineTo(ox+a.X*em, oy+a.Y*em)
			case geometry.SegQuadTo:
				path.QuadTo(ox+a.X*em, oy+a.Y*em, ox+b.X*em, oy+b.Y*em)
			case geometry.SegCubeTo:
				path.CubeTo(ox+a.X*em, oy+a.Y*em, ox+b.X*em, oy+b.Y*em, ox+c.X*em, oy+c.Y*em)
			case geometry.SegClose:
				path.Close()
			}
		}
		p.FillPath(&path, color)
	}
}
