package mathrender

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/caelyreth/untie/display"
	"github.com/caelyreth/untie/geometry"
	"github.com/caelyreth/untie/identity"
	"github.com/caelyreth/untie/ir"
)

var (
	continuedAlign = regexp.MustCompile(`^\\cfrac\s*\[([lr])\]`)
	customBar      = regexp.MustCompile(`^\\(?:above\s*\{?|genfrac\s*(?:\{[^{}]*\}|\\[a-zA-Z]+|.)\s*(?:\{[^{}]*\}|\\[a-zA-Z]+|.)\s*\{)\s*\+?([\d.]+)\s*(pt|em|ex|mu|dip)`)
)

func (d *decorations) fraction(f *ir.Fraction, src string) error {
	if strings.HasPrefix(src, `\cfrac`) {
		if m := continuedAlign.FindStringSubmatch(src); m != nil {
			*d = append(*d, decoration{node: f, command: m[1]})
		}
		return nil
	}
	if !strings.HasPrefix(src, `\genfrac`) && !strings.HasPrefix(src, `\above`) {
		return nil
	}
	m := customBar.FindStringSubmatch(src)
	if m == nil {
		return nil
	}
	width, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return err
	}
	switch m[2] {
	case "pt":
		width *= 4.0 / 3
	case "em":
		width *= Em
	case "ex":
		width *= Em / 2
	case "mu":
		width *= Em / 18.0
	}
	if width <= 0 {
		return nil
	}
	// Reserve space above and below the math axis before laying out any
	// enclosing root, fraction, or delimiter.
	gap, err := ir.DipLength(width / 2)
	if err != nil {
		return err
	}
	top := ir.NewBox(f.Numerator.NodeBase().Span, f.Numerator)
	bottom := ir.NewBox(f.Denominator.NodeBase().Span, f.Denominator)
	top.Padding[2], bottom.Padding[0] = gap, gap
	f.Numerator, f.Denominator = top, bottom
	*d = append(*d, decoration{node: f, thickness: float32(width)})
	return nil
}

func adjustFraction(box *display.Box, areas map[identity.NodeID]geometry.Rect, f *ir.Fraction, m decoration) {
	for i := range box.Items {
		it := &box.Items[i]
		if it.NodeID != f.NodeID || it.Kind != display.ItemRule {
			continue
		}
		if m.thickness > 0 {
			it.Rect.Y += (it.Rect.Height - m.thickness) / 2
			it.Rect.Height = m.thickness
			it.Bound = it.Rect
		} else {
			top := areas[f.Numerator.NodeBase().NodeID]
			dx := it.Rect.X - top.X
			if m.command == "r" {
				dx += it.Rect.Width - top.Width
			}
			shiftHorizontal(box, f.Numerator, dx)
		}
		return
	}
}
