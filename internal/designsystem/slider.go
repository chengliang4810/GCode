package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// StepSlider reserves space for the native tick marks.
func StepSlider(value *float64, lo, hi, step float64) ui.Element {
	// Native tick marks need seven theme spaces even when the text is small.
	c := ui.Current()
	height := max(design.Controls().SliderHeight, c.Theme().Space(7))
	// TODO(mygo 1.0): .Height(height) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.StepSlider(value, lo, hi, step).Style(style.Height(height))
}

// HorizontalScrollbar gives native keyboard, focus, range and drag
// semantics to the table's floating scrollbar.
func HorizontalScrollbar(value *float64, maximum, viewport float32) ui.Element {
	c := ui.Current()
	s, t := design.Controls(), c.Theme()
	thumb := max(s.ScrollbarMinThumb, viewport*viewport/max(float32(1), viewport+maximum))
	fraction := float32(*value) / max(float32(1), maximum)
	// TODO(mygo 1.0): .Height(s.ScrollbarHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(thumb / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	bar := ui.SliderBase(value, 0, float64(max(float32(1), maximum)), ui.SliderOptions{Step: 1}).
		Style(style.Height(s.ScrollbarHeight), style.Padding(0, thumb/2)).FocusRing(false)
	focused := bar.FocusVisible()
	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(ui.Rect{X: r.X, Y: r.Y + (r.H-8)/2, W: r.W, H: 8}, style.Palette.Text.Alpha(.04), 4)
		x := r.X + max(float32(0), r.W-thumb)*min(float32(1), max(float32(0), fraction))
		p.Fill(ui.Rect{X: x, Y: r.Y + (r.H-10)/2, W: min(thumb, r.W), H: 10}, style.Palette.Text.Alpha(.25), 5)
	})
	// The bar hides the native ring to paint its own thumb, so the keyboard
	// focus rings the thumb itself, inside the row it occupies.
	bar.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !focused {
			return
		}
		x := r.X + max(float32(0), r.W-thumb)*min(float32(1), max(float32(0), fraction))
		// TODO(mygo 1.0): p.FocusRing takes one radius in 1.0, not four: p.FocusRing(r, radius) (was [4]float32{5, 5, 5, 5})
		p.FocusRing(ui.Rect{X: x, Y: r.Y + (r.H-10)/2, W: min(thumb, r.W), H: 10}, [4]float32{5, 5, 5, 5})
	})
	return bar
}
