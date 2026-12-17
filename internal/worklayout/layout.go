package worklayout

import "math"

// Layout resolves the tree's stored ratios into rectangles inside area.
//
// Leaves tile the area without a gap: the 1px seam of section 2 lives on the
// shared edge and is drawn by the shell, so layout math never reserves space for
// it. Ratio math stays exact here; pixel rounding belongs to the renderer.
func Layout(t Tree, area Rect) map[PaneID]Rect {
	rects := make(map[PaneID]Rect)
	layoutInto(t, area, rects)
	return rects
}

func layoutInto(t Tree, area Rect, out map[PaneID]Rect) {
	switch n := t.(type) {
	case *Leaf:
		out[n.ID] = area
	case *Split:
		first, second := divide(area, n.Axis, normalizedRatio(n.Ratio))
		layoutInto(n.First, first, out)
		layoutInto(n.Second, second, out)
	}
}

// divide splits area into a first and a second part of the same total extent.
// The second extent is derived by subtraction so both parts always sum to the
// original size instead of drifting by a rounding step.
func divide(area Rect, axis Axis, ratio float64) (Rect, Rect) {
	if axis == AxisHorizontal {
		firstWidth := area.W * ratio
		return Rect{X: area.X, Y: area.Y, W: firstWidth, H: area.H},
			Rect{X: area.X + firstWidth, Y: area.Y, W: area.W - firstWidth, H: area.H}
	}
	firstHeight := area.H * ratio
	return Rect{X: area.X, Y: area.Y, W: area.W, H: firstHeight},
		Rect{X: area.X, Y: area.Y + firstHeight, W: area.W, H: area.H - firstHeight}
}

// normalizedRatio keeps a stored ratio usable: NaN becomes an even split and
// out-of-range values are clamped so a damaged tree still tiles the area.
func normalizedRatio(ratio float64) float64 {
	if math.IsNaN(ratio) {
		return 0.5
	}
	return min(max(ratio, 0), 1)
}
