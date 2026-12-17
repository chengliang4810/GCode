package worklayout

// Path names one split node from the root: each step is the child to follow,
// 0 for First and 1 for Second. The empty path is the root itself, so a seam of
// the outermost split and a seam three levels down use one vocabulary.
type Path []int

// SplitAt follows path to the split node it names. A leaf, a missing child or a
// step that is neither 0 nor 1 is not a split.
func splitAt(t Tree, path Path) (*Split, bool) {
	node := t
	for _, step := range path {
		split, ok := node.(*Split)
		if !ok || (step != 0 && step != 1) {
			return nil, false
		}
		if step == 0 {
			node = split.First
			continue
		}
		node = split.Second
	}
	split, ok := node.(*Split)
	return split, ok
}

// rectAt is the box the split at path occupies inside area.
func rectAt(t Tree, area Rect, path Path) (Rect, bool) {
	node := t
	for _, step := range path {
		split, ok := node.(*Split)
		if !ok || (step != 0 && step != 1) {
			return Rect{}, false
		}
		first, second := divide(area, split.Axis, normalizedRatio(split.Ratio))
		if step == 0 {
			node, area = split.First, first
			continue
		}
		node, area = split.Second, second
	}
	if node == nil {
		return Rect{}, false
	}
	return area, true
}

// SplitRatio reports the ratio stored at path, for a seam that shows the share
// its divider currently gives the first side.
func SplitRatio(t Tree, path Path) (float64, bool) {
	split, ok := splitAt(t, path)
	if !ok {
		return 0, false
	}
	return normalizedRatio(split.Ratio), true
}

// SplitRect reports the box the split at path fills inside area: the span a
// pointer's travel is measured against.
func SplitRect(t Tree, area Rect, path Path) (Rect, bool) {
	rect, ok := rectAt(t, area, path)
	return rect, ok
}

// SplitAxis reports the orientation of the split at path, so a keyboard step
// moves along the seam that split drew.
func SplitAxis(t Tree, path Path) (Axis, bool) {
	split, ok := splitAt(t, path)
	if !ok {
		return AxisHorizontal, false
	}
	return split.Axis, true
}

// MinExtent reports the smallest extent a subtree can take along axis: a leaf
// needs its kind's floor, a split whose axis matches adds its two children and
// one whose axis crosses takes the larger of the two. Windows and DPI changes
// re-derive the ratios, so this is what keeps a drag from squeezing a leaf
// below the size it can still draw.
func MinExtent(t Tree, axis Axis, c Constraints) float64 {
	switch n := t.(type) {
	case *Leaf:
		return c.MinSize(n.Kind).along(axis)
	case *Split:
		if n.Axis == axis {
			return MinExtent(n.First, axis, c) + MinExtent(n.Second, axis, c)
		}
		return max(MinExtent(n.First, axis, c), MinExtent(n.Second, axis, c))
	}
	return 0
}

// RatioLimits reports the range the split at path may move its divider through
// before either side falls under its minimum. ok is false for a split that
// cannot be laid out at all: a stale path, or a subtree that is already too
// small across the axis for any ratio to help.
func RatioLimits(t Tree, area Rect, path Path, c Constraints) (low, high float64, ok bool) {
	split, found := splitAt(t, path)
	if !found {
		return 0, 0, false
	}
	rect, found := rectAt(t, area, path)
	if !found {
		return 0, 0, false
	}
	span := rect.Along(split.Axis)
	if span <= 0 {
		return 0, 0, false
	}
	across := max(MinExtent(split.First, split.Axis.Other(), c), MinExtent(split.Second, split.Axis.Other(), c))
	if rect.Across(split.Axis) < across {
		return 0, 0, false
	}
	low = MinExtent(split.First, split.Axis, c) / span
	high = 1 - MinExtent(split.Second, split.Axis, c)/span
	if low > high {
		return 0, 0, false
	}
	return low, high, true
}

// SetRatio moves one split's divider and returns a new tree: every other node,
// and every leaf's identity, is shared with the tree it came from. The ratio is
// clamped to the unit interval so a damaged value cannot make the tree tile
// wrong, and an unknown path returns the tree unchanged.
func SetRatio(t Tree, path Path, ratio float64) Tree {
	return setRatio(t, path, normalizedRatio(ratio))
}

func setRatio(t Tree, path Path, ratio float64) Tree {
	split, ok := t.(*Split)
	if !ok {
		return t
	}
	if len(path) == 0 {
		return &Split{Axis: split.Axis, Ratio: ratio, First: split.First, Second: split.Second}
	}
	if path[0] != 0 && path[0] != 1 {
		return t
	}
	rest := path[1:]
	if path[0] == 0 {
		return &Split{Axis: split.Axis, Ratio: split.Ratio, First: setRatio(split.First, rest, ratio), Second: split.Second}
	}
	return &Split{Axis: split.Axis, Ratio: split.Ratio, First: split.First, Second: setRatio(split.Second, rest, ratio)}
}
