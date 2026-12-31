package worklayout

import (
	"math"
	"math/bits"
	"slices"
)

const MaxPanes = 9

// Visible projects a saved tree into the available area. Collapsing never
// changes the owner's tree, even when the remaining ratios must be clamped.
func Visible(tree Tree, active PaneID, before Tree, c Constraints) Tree {
	if tree == nil {
		return nil
	}
	fits := func(t Tree) bool {
		return MinExtent(t, AxisHorizontal, c) <= c.Area.W && MinExtent(t, AxisVertical, c) <= c.Area.H
	}
	if fits(tree) {
		return fitRatios(tree, c.Area, c)
	}
	focus, ok := findLeaf(tree, active)
	if !ok {
		return tree
	}
	prior := Layout(before, c.Area)
	boxes := Layout(tree, c.Area)
	center := boxes[active]
	distance := func(id PaneID) float64 {
		box := boxes[id]
		return math.Hypot(box.X+box.W/2-center.X-center.W/2, box.Y+box.H/2-center.Y-center.H/2)
	}
	others := slices.DeleteFunc(Leaves(tree), func(l Leaf) bool { return l.ID == active })
	// A larger stored workspace must not make the subset search unbounded.
	if len(others) >= MaxPanes {
		slices.SortStableFunc(others, func(a, b Leaf) int {
			d := distance(a.ID) - distance(b.ID)
			if d < 0 {
				return -1
			}
			if d > 0 {
				return 1
			}
			return 0
		})
		others = others[:MaxPanes-1]
	}
	var best Tree = &focus
	count, kept, far := 0, 0, math.Inf(1)
	keep := map[PaneID]bool{active: true}
	for mask := 1; mask < 1<<len(others); mask++ {
		n := bits.OnesCount(uint(mask))
		if n < count {
			continue
		}
		stayed, total := 0, 0.
		for i, l := range others {
			on := mask&(1<<i) != 0
			keep[l.ID] = on
			if on {
				if _, ok := prior[l.ID]; ok {
					stayed++
				}
				total += distance(l.ID)
			}
		}
		if n == count && (stayed < kept || stayed == kept && total >= far) {
			continue
		}
		candidate := filterVisible(tree, keep)
		if fits(candidate) {
			best, count, kept, far = candidate, n, stayed, total
		}
	}
	return fitRatios(best, c.Area, c)
}

func filterVisible(tree Tree, keep map[PaneID]bool) Tree {
	switch n := tree.(type) {
	case *Leaf:
		if keep[n.ID] {
			return n
		}
	case *Split:
		a, b := filterVisible(n.First, keep), filterVisible(n.Second, keep)
		if a == nil {
			return b
		}
		if b == nil {
			return a
		}
		if a == n.First && b == n.Second {
			return n
		}
		return &Split{Axis: n.Axis, Ratio: n.Ratio, First: a, Second: b}
	}
	return nil
}

func fitRatios(tree Tree, area Rect, c Constraints) Tree {
	n, ok := tree.(*Split)
	if !ok {
		return tree
	}
	span := area.Along(n.Axis)
	if span <= 0 {
		return tree
	}
	ratio := min(max(n.Ratio, MinExtent(n.First, n.Axis, c)/span), 1-MinExtent(n.Second, n.Axis, c)/span)
	a, b := divide(area, n.Axis, ratio)
	first, second := fitRatios(n.First, a, c), fitRatios(n.Second, b, c)
	if first == n.First && second == n.Second && math.Abs(ratio-n.Ratio) < 1e-12 {
		return tree
	}
	return &Split{Axis: n.Axis, Ratio: ratio, First: first, Second: second}
}

// SetVisibleRatio maps the divider back to the common ancestor of the two
// displayed branches. A hidden sibling never inherits a visible seam's ratio.
func SetVisibleRatio(tree, shown Tree, path Path, ratio float64) Tree {
	if tree == shown {
		return SetRatio(tree, path, ratio)
	}
	seam, ok := splitAt(shown, path)
	if !ok {
		return tree
	}
	a, b := Leaves(seam.First)[0].ID, Leaves(seam.Second)[0].ID
	var full Path
	node := tree
	for {
		split, ok := node.(*Split)
		if !ok {
			return tree
		}
		_, x := findLeaf(split.First, a)
		_, y := findLeaf(split.First, b)
		if x != y {
			return SetRatio(tree, full, ratio)
		}
		if x {
			full = append(full, 0)
			node = split.First
		} else {
			full = append(full, 1)
			node = split.Second
		}
	}
}
