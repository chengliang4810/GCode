package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

// StepSlider reserves space for the native tick marks.
func StepSlider(c *ui.Context, value *float64, lo, hi, step float64) ui.Element {
	// Native tick marks need seven theme spaces even when the text is small.
	height := max(design.Controls().SliderHeight, c.Theme().Space(7))
	return ui.StepSlider(c, value, lo, hi, step).Height(height)
}

// HorizontalScrollbar gives native keyboard, focus, range and drag
// semantics to the table's floating scrollbar.
func HorizontalScrollbar(c *ui.Context, value *float64, maximum, viewport float32) ui.Element {
	s, t := design.Controls(), c.Theme()
	thumb := max(s.ScrollbarMinThumb, viewport*viewport/max(float32(1), viewport+maximum))
	fraction := float32(*value) / max(float32(1), maximum)
	bar := ui.SliderBase(c, value, 0, float64(max(float32(1), maximum))).Step(1).
		Height(s.ScrollbarHeight).Padding(0, thumb/2).FocusRing(false)
	focused := bar.FocusVisible()
	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(ui.Rect{X: r.X, Y: r.Y + (r.H-8)/2, W: r.W, H: 8}, t.Text.Alpha(.04), 4)
		x := r.X + max(float32(0), r.W-thumb)*min(float32(1), max(float32(0), fraction))
		p.Fill(ui.Rect{X: x, Y: r.Y + (r.H-10)/2, W: min(thumb, r.W), H: 10}, t.Text.Alpha(.25), 5)
	})
	// The bar hides the native ring to paint its own thumb, so the keyboard
	// focus rings the thumb itself, inside the row it occupies.
	bar.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !focused {
			return
		}
		x := r.X + max(float32(0), r.W-thumb)*min(float32(1), max(float32(0), fraction))
		p.FocusRing(ui.Rect{X: x, Y: r.Y + (r.H-10)/2, W: min(thumb, r.W), H: 10}, [4]float32{5, 5, 5, 5})
	})
	return bar
}
