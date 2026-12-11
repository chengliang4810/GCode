package designsystem

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// StepSlider reserves space for the native tick marks.
func StepSlider(value *float64, lo, hi, step float64) ui.Element {
	position := ui.NewSignal(*value)
	return StepSliderSignal(position, lo, hi, step).OnChange(func() { *value = position.Peek() })
}

// StepSliderSignal shares the stepped slider geometry with reactive forms.
func StepSliderSignal(position *ui.Signal[float64], lo, hi, step float64) ui.Element {
	c := ui.Current()
	return ui.StepSlider(position, lo, hi, step).
		Style(style.Height(func() float32 { return max(design.Controls().SliderHeight, c.Theme().Space(7)) }))
}

// HorizontalScrollbar gives native keyboard, focus, range and drag
// semantics to the table's floating scrollbar.
func HorizontalScrollbar(value *float64, maximum, viewport float32) ui.Element {
	position := ui.NewSignal(*value)
	return HorizontalScrollbarSignal(position, maximum, viewport).OnChange(func() { *value = position.Peek() })
}

// HorizontalScrollbarSignal binds the scrollbar to a reactive scroll offset.
func HorizontalScrollbarSignal(position *ui.Signal[float64], maximum, viewport float32) ui.Element {
	s := design.Controls()
	thumb := max(s.ScrollbarMinThumb, viewport*viewport/max(float32(1), viewport+maximum))
	bar := ui.SliderBase(position, 0, float64(max(float32(1), maximum)), ui.SliderOptions{Step: 1}).
		Style(style.Height(s.ScrollbarHeight), style.Padding(0, thumb/2)).FocusRing(false)
	offset := func(r ui.Rect) float32 {
		fraction := float32(position.Peek()) / max(float32(1), maximum)
		return r.X + max(float32(0), r.W-thumb)*min(float32(1), max(float32(0), fraction))
	}
	ui.Effect(func() { position.Get(); bar.FocusVisible(); bar.Repaint() })
	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(ui.Rect{X: r.X, Y: r.Y + (r.H-8)/2, W: r.W, H: 8}, style.Palette.Text.Alpha(.04), 4)
		x := offset(r)
		p.Fill(ui.Rect{X: x, Y: r.Y + (r.H-10)/2, W: min(thumb, r.W), H: 10}, style.Palette.Text.Alpha(.25), 5)
	})
	// The bar hides the native ring to paint its own thumb, so the keyboard
	// focus rings the thumb itself, inside the row it occupies.
	bar.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !bar.FocusVisible() {
			return
		}
		x := offset(r)
		p.FocusRing(ui.Rect{X: x, Y: r.Y + (r.H-10)/2, W: min(thumb, r.W), H: 10}, 5)
	})
	return bar
}
