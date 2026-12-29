package mathrender

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/caelyreth/untie/display"
	"github.com/caelyreth/untie/geometry"
	"github.com/caelyreth/untie/ir"
)

var boxOptions = regexp.MustCompile(`\\(?:bbox\s*\[([^][]*)\]|enclose\s*\{([^{}]*)\}(?:\s*\[([^][]*)\])?|scalebox\s*\{\s*([\d.]+)\s*\})`)
var boxSize = regexp.MustCompile(`^([\d.]+)\s*(pt|em|ex|mu|dip)$`)

func parseBoxOptions(token string) string {
	cmd := `\boxed`
	if strings.HasPrefix(token, `\scalebox`) {
		cmd = `\fbox`
	}
	return cmd + strings.Repeat(" ", len(token)-len(cmd))
}

func boxLength(s string) (ir.Length, error) {
	m := boxSize.FindStringSubmatch(normalizeDimension(s))
	if m != nil {
		n, err := strconv.ParseFloat(m[1], 64)
		if err == nil && n >= 0 && n <= 1024 {
			switch m[2] {
			case "pt":
				return ir.PtLength(n)
			case "em":
				return ir.EmLength(n)
			case "ex":
				return ir.ExLength(n)
			case "mu":
				return ir.MuLength(n)
			case "dip":
				return ir.DipLength(n)
			}
		}
	}
	return ir.Length{}, errors.New("invalid box size")
}

func boxPaint(spec string) (ir.Paint, error) {
	c, ok := explicitColor("", strings.Trim(strings.TrimSpace(spec), `'"`))
	if !ok {
		return ir.Paint{}, errors.New("invalid box color")
	}
	return ir.Paint{Explicit: c, HasExplicit: true}, nil
}

func (d *decorations) formatBox(b *ir.Box, src, command string) error {
	opts := boxOptions.FindStringSubmatch(src)
	b.Padding = [4]ir.Length{}
	b.HasBorder = false
	if opts == nil || !strings.HasPrefix(src, opts[0]) {
		if command == "bbox" {
			return nil
		}
		return errors.New("missing box options")
	}
	var padding ir.Length
	var err error
	switch command {
	case "scalebox":
		n, err := strconv.ParseFloat(opts[4], 64)
		if err != nil || !(n > 0 && n <= 32) {
			return errors.New("invalid scale")
		}
		style := ir.NewStyle(b.Body.NodeBase().Span, b.Body)
		style.FontSize, err = ir.PercentLength(100 * n)
		style.SetFontSize = true
		b.Body = style
		return err
	case "bbox":
		for opt := range strings.SplitSeq(opts[1], ",") {
			part := strings.TrimSpace(opt)
			if border, ok := strings.CutPrefix(part, "border:"); ok {
				fields := strings.Fields(border)
				if len(fields) != 3 || fields[1] != "solid" {
					return errors.New("invalid box border")
				}
				b.BorderWidth, err = boxLength(fields[0])
				if err != nil {
					return err
				}
				b.Border, err = boxPaint(fields[2])
				b.HasBorder = !b.BorderWidth.IsZero()
			} else if part != "" && (part[0] >= '0' && part[0] <= '9' || part[0] == '.') {
				padding, err = boxLength(part)
			} else if part != "" {
				b.Fill, err = boxPaint(part)
				b.HasFill = true
			}
			if err != nil {
				return err
			}
		}
	case "enclose":
		b.HasBorder = true
		padding = ir.RawLength(ir.LengthEm, 220000)
		for opt := range strings.SplitSeq(opts[3], ",") {
			key, value, _ := strings.Cut(strings.TrimSpace(opt), "=")
			switch strings.TrimSpace(key) {
			case "mathcolor":
				b.Border, err = boxPaint(value)
				b.Body = ir.NewColor(b.Body.NodeBase().Span, b.Body, b.Border)
			case "mathbackground":
				b.Fill, err = boxPaint(value)
				b.HasFill = true
			case "padding":
				padding, err = boxLength(strings.TrimSpace(value))
			case "":
			default:
				return errors.New("invalid enclosure attribute")
			}
			if err != nil {
				return err
			}
		}
		shapes := strings.Fields(strings.ReplaceAll(opts[2], ",", " "))
		if len(shapes) == 0 || len(shapes) > 12 {
			return errors.New("invalid enclosure")
		}
		for _, shape := range shapes {
			switch shape {
			case "box", "left", "right", "top", "bottom", "horizontalstrike", "verticalstrike", "updiagonalstrike", "downdiagonalstrike", "longdiv", "actuarial", "madruwb", "circle":
			case "roundedbox":
				if len(shapes) > 1 {
					return errors.New("combined rounded box")
				}
				b.Radius = ir.RawLength(ir.LengthEm, 200000)
			default:
				return errors.New("invalid enclosure shape")
			}
		}
		if len(shapes) != 1 || (shapes[0] != "box" && shapes[0] != "roundedbox") {
			*d = append(*d, decoration{node: b, command: "enclose " + strings.Join(shapes, " ")})
		}
	}
	for i := range b.Padding {
		b.Padding[i] = padding
	}
	return nil
}

// Multiple integrals have no Unicode glyphs for contour orientation.
// Use the actual stretched glyph's ink bounds to position the contour.
func directedIntegral(box *display.Box, glyph *ir.Glyph, counter bool) {
	for _, it := range box.Items {
		if it.NodeID != glyph.NodeID || it.Kind != display.ItemGlyphPath {
			continue
		}
		b := it.Bound
		w, h := b.Width*.87, b.Height*.38
		size := min(w*.11, h*.21)
		cmd := "clockwise"
		if counter {
			cmd = "counter"
		}
		path := enclosurePath("circle "+cmd, w, h, size*2.6)
		it.Em = 1
		it.At = geometry.Point{X: b.X + (b.Width-w)/2, Y: b.Y + (b.Height-h)/2}
		local := geometry.Rect{Y: -size, Width: w, Height: h + size}
		it.Bound = geometry.Rect{X: it.At.X, Y: it.At.Y - size, Width: w, Height: h + size}
		it.PathIndex = len(box.Paths)
		box.Paths = append(box.Paths, display.PathTemplate{Bound: local, Segments: path})
		box.Items = append(box.Items, it)
		return
	}
}

func enclosurePath(shapes string, w, h, space float32) geometry.Path {
	var path geometry.Path
	point := func(x, y float32) geometry.Point { return geometry.Point{X: x, Y: y} }
	move := func(x, y float32) {
		path = append(path, geometry.Segment{Op: geometry.SegMoveTo, Points: [3]geometry.Point{point(x, y)}})
	}
	line := func(x, y float32) {
		path = append(path, geometry.Segment{Op: geometry.SegLineTo, Points: [3]geometry.Point{point(x, y)}})
	}
	curve := func(a, b, c geometry.Point) {
		path = append(path, geometry.Segment{Op: geometry.SegCubeTo, Points: [3]geometry.Point{a, b, c}})
	}
	closePath := func() { path = append(path, geometry.Segment{Op: geometry.SegClose}) }
	rect := func(x, y, right, bottom float32) {
		move(x, y)
		line(right, y)
		line(right, bottom)
		line(x, bottom)
		closePath()
	}
	t := min(space/10, w/6, h/6)
	oval := func(a, b float32) {
		const k = 0.55228475
		x, y := w/2, h/2
		move(x+a, y)
		curve(point(x+a, y+k*b), point(x+k*a, y+b), point(x, y+b))
		curve(point(x-k*a, y+b), point(x-a, y+k*b), point(x-a, y))
		curve(point(x-a, y-k*b), point(x-k*a, y-b), point(x, y-b))
		curve(point(x+k*a, y-b), point(x+a, y-k*b), point(x+a, y))
		closePath()
	}
	for shape := range strings.FieldsSeq(shapes) {
		switch shape {
		case "circle":
			oval(w/2, h/2)
			oval(t-w/2, h/2-t)
		case "clockwise", "counter":
			r := space / 2.6
			if shape == "counter" {
				r = -r
			}
			move(w/2+r, 0)
			line(w/2-r, r)
			line(w/2-r, -r)
			closePath()
		case "horizontalstrike":
			rect(0, (h-t)/2, w, (h+t)/2)
		case "verticalstrike":
			rect((w-t)/2, 0, (w+t)/2, h)
		case "updiagonalstrike":
			move(0, h-t)
			line(w-t, 0)
			line(w, 0)
			line(w, t)
			line(t, h)
			line(0, h)
			closePath()
		case "downdiagonalstrike":
			move(0, 0)
			line(t, 0)
			line(w, h-t)
			line(w, h)
			line(w-t, h)
			line(0, t)
			closePath()
		case "longdiv":
			rect(0, 0, w, t)
			bend := min(w/3, h/4)
			move(0, 0)
			curve(point(bend, h/3), point(bend, 2*h/3), point(0, h))
			line(t, h)
			curve(point(bend+t, 2*h/3), point(bend+t, h/3), point(t, 0))
			closePath()
		default:
			if shape == "box" || shape == "top" || shape == "actuarial" {
				rect(0, 0, w, t)
			}
			if shape == "box" || shape == "bottom" || shape == "madruwb" {
				rect(0, h-t, w, h)
			}
			if shape == "box" || shape == "left" {
				rect(0, 0, t, h)
			}
			if shape == "box" || shape == "right" || shape == "actuarial" || shape == "madruwb" {
				rect(w-t, 0, w, h)
			}
		}
	}
	return path
}
