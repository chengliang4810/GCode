package workbench

import (
	"gcode/internal/design"
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// imageGeometry ports the bounded fit, anchor-preserving zoom and pan policy
// from the frozen reference's crates/ui/src/image_viewer.rs.
type imageGeometry struct {
	naturalW, naturalH, width, height, scale, panX, panY float32
	fitted                                               bool
}

func finite(v float32) bool                { return !float32NaN(v) && !math.IsInf(float64(v), 0) }
func float32NaN(v float32) bool            { return v != v }
func (g *imageGeometry) fitScale() float32 { return min(g.width/g.naturalW, g.height/g.naturalH, 1) }
func (g *imageGeometry) resize(nw, nh, w, h float32) {
	if !finite(nw) || !finite(nh) || !finite(w) || !finite(h) || min(nw, nh, w, h) <= 0 {
		return
	}
	if g.scale <= 0 {
		g.fitted = true
	}
	g.naturalW, g.naturalH, g.width, g.height = nw, nh, w, h
	if g.fitted {
		g.fit()
	} else {
		g.clampPan()
	}
}
func (g *imageGeometry) fit() { g.scale = g.fitScale(); g.panX, g.panY = 0, 0; g.fitted = true }
func (g *imageGeometry) clampPan() {
	x := max((g.naturalW*g.scale-g.width)/2, 0)
	y := max((g.naturalH*g.scale-g.height)/2, 0)
	g.panX = max(-x, min(x, g.panX))
	g.panY = max(-y, min(y, g.panY))
}
func (g *imageGeometry) zoom(scale, x, y float32) {
	if !finite(scale) || !finite(x) || !finite(y) || scale <= 0 || g.scale <= 0 {
		return
	}
	maximum := max(min(131072/max(g.naturalW, g.naturalH), 32), g.fitScale())
	scale = max(min(g.fitScale(), .01), min(maximum, scale))
	ratio := scale / g.scale
	x -= g.width / 2
	y -= g.height / 2
	g.panX = x - (x-g.panX)*ratio
	g.panY = y - (y-g.panY)*ratio
	g.scale = scale
	g.fitted = false
	g.clampPan()
}
func (g *imageGeometry) pan(dx, dy float32) {
	if finite(dx) && finite(dy) {
		g.panX += dx
		g.panY += dy
		g.clampPan()
	}
}
func (g *imageGeometry) origin() (float32, float32) {
	return (g.width-g.naturalW*g.scale)/2 + g.panX, (g.height-g.naturalH*g.scale)/2 + g.panY
}

// ImageViewport keeps zoom and pan across mounts without retaining scene elements.
type ImageViewport struct {
	geometry *ui.Signal[imageGeometry]
}

func (v *ImageViewport) geometrySignal() *ui.Signal[imageGeometry] {
	if v.geometry == nil {
		v.geometry = ui.NewSignal(imageGeometry{})
	}
	return v.geometry
}

func (v *ImageViewport) updateGeometry(edit func(*imageGeometry)) {
	v.geometrySignal().Update(func(geometry imageGeometry) imageGeometry {
		edit(&geometry)
		return geometry
	})
}

func (v *ImageViewport) View(image ui.ImageSource) ui.Element {
	nw, nh := float32(1), float32(1)
	switch image := image.(type) {
	case *ui.SVG:
		nw, nh = image.Size()
	case *ui.Bitmap:
		w, h := image.Size()
		nw, nh = float32(w), float32(h)
	}
	geometry := v.geometrySignal()
	dragging := ui.NewSignal(false)
	var last ui.Point
	viewport := ui.Box().Style(style.Grow(1), style.Width(style.Fill), style.Overflow(style.Clip),
		style.Cursor(func() style.CursorShape {
			if dragging.Get() {
				return style.CursorGrabbing
			}
			return style.CursorGrab
		})).Focusable().Label(tr("Image preview"))
	size := viewport.Size()
	ui.Watch(size.Get, func(size, _ ui.Size) {
		v.updateGeometry(func(g *imageGeometry) { g.resize(nw, nh, size.Width, size.Height) })
	})
	viewport.OnPinch(func(e ui.Pinch) {
		v.updateGeometry(func(g *imageGeometry) { g.zoom(g.scale*e.Scale, e.X, e.Y) })
	}).OnScroll(func(e ui.ScrollEvent) bool {
		v.updateGeometry(func(g *imageGeometry) {
			if e.Mods&ui.Ctrl != 0 {
				g.zoom(g.scale*float32(math.Exp(float64(-e.DY*.0025))), e.X, e.Y)
			} else {
				g.pan(-e.DX, -e.DY)
			}
		})
		return true
	}).OnPointer(func(e ui.PointerEvent) {
		switch e.Kind {
		case ui.PointerPress:
			if e.Button == 0 {
				last = ui.Point{X: e.X, Y: e.Y}
				dragging.Set(true)
			}
		case ui.PointerMove:
			if dragging.Peek() {
				v.updateGeometry(func(g *imageGeometry) { g.pan(e.X-last.X, e.Y-last.Y) })
				last = ui.Point{X: e.X, Y: e.Y}
			}
		case ui.PointerRelease, ui.PointerCancel:
			dragging.Set(false)
		}
	})
	viewport.Children(func() {
		ui.Image(func() ui.ImageSource { return image }).Fit(ui.Contain).Style(
			style.Position(style.Absolute), style.Dynamic(func() style.Attr {
				g := geometry.Get()
				x, y := g.origin()
				return style.Of(style.Left(x), style.Top(y), style.Width(nw*g.scale), style.Height(nh*g.scale))
			}))
	})
	return viewport
}

func (s *State) imageDialog() {
	c := ui.Current()
	p := s.palette()
	size := c.Size()
	ui.DialogBase(s.imageOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, .8)))
		panel.Style(style.Width(func() float32 { return max(300, size.Get().Width-64) }),
			style.Height(func() float32 { return max(200, size.Get().Height-64) }),
			style.Radius(10), style.Background(p.Background), style.Padding(8))
		d := s.documents[s.imageID]
		if d == nil || d.image == nil {
			return
		}
		ui.Row().Style(style.Height(30), style.Padding(0, 8), style.Align(style.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(d.file.Name).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(p.Muted))
			ui.Spacer()
			s.iconButton("close", "Close image", func() { s.imageOpen.Set(false) })
		})
		s.imageViewer.View(d.image)
	})
}
