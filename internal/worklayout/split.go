package worklayout

// SplitAt inserts leaf next to target on the given side (section 3).
//
// A split always gives the new pane half of the target leaf (ratio .5). Both
// halves are measured against both kinds' minima: a side that cannot keep both
// halves at or above their own floor is refused whole rather than squeezed to a
// share other than half (section 3). The new pane keeps the target's extent
// across the axis, so that extent must also satisfy both kinds' floors.
//
// ok reports whether the drop is usable. A false result returns the tree
// unchanged: the caller must disable that band (section 6) instead of forcing a
// split. The caller also owns pane IDs, because only it knows what the new pane
// shows; the returned leaf is the inserted one.
func SplitAt(t Tree, target PaneID, side Side, leaf Leaf, c Constraints) (Tree, Leaf, bool) {
	if len(Leaves(t)) >= MaxPanes || leaf.ID == "" || c.Area.W <= 0 || c.Area.H <= 0 {
		return t, Leaf{}, false
	}
	// A pane ID appears in at most one leaf (section 1), so a duplicate is a
	// programming error rather than a layout edit.
	if _, exists := findLeaf(t, leaf.ID); exists {
		return t, Leaf{}, false
	}
	targetLeaf, found := findLeaf(t, target)
	if !found {
		return t, Leaf{}, false
	}
	display := t
	if c.Visible != nil {
		display = c.Visible
	}
	rect, found := Layout(display, c.Area)[target]
	if !found {
		return t, Leaf{}, false
	}

	axis := side.Axis()
	span := rect.Along(axis)
	if span <= 0 {
		return t, Leaf{}, false
	}
	if rect.Across(axis) < c.MinSize(leaf.Kind).across(axis) ||
		rect.Across(axis) < c.MinSize(targetLeaf.Kind).across(axis) {
		return t, Leaf{}, false
	}
	// Both halves take exactly half the target's extent: refuse the split when
	// either kind's minimum cannot hold in its half.
	half := span / 2
	if half < c.MinSize(leaf.Kind).along(axis) || half < c.MinSize(targetLeaf.Kind).along(axis) {
		return t, Leaf{}, false
	}

	const fraction = 0.5
	newNode := &Leaf{Kind: leaf.Kind, ID: leaf.ID}
	targetNode := Tree(&Leaf{Kind: targetLeaf.Kind, ID: target})
	var node Tree
	if side == SideLeft || side == SideTop {
		node = &Split{Axis: axis, Ratio: fraction, First: newNode, Second: targetNode}
	} else {
		node = &Split{Axis: axis, Ratio: fraction, First: targetNode, Second: newNode}
	}
	next, replaced := replaceLeaf(t, target, node)
	if !replaced {
		return t, Leaf{}, false
	}
	return next, *newNode, true
}

// replaceLeaf rebuilds the path to the replaced leaf so the caller's tree keeps
// its identity and the returned tree shares untouched subtrees.
func replaceLeaf(t Tree, id PaneID, replacement Tree) (Tree, bool) {
	switch n := t.(type) {
	case *Leaf:
		if n.ID != id {
			return n, false
		}
		return replacement, true
	case *Split:
		if first, replaced := replaceLeaf(n.First, id, replacement); replaced {
			return &Split{Axis: n.Axis, Ratio: n.Ratio, First: first, Second: n.Second}, true
		}
		if second, replaced := replaceLeaf(n.Second, id, replacement); replaced {
			return &Split{Axis: n.Axis, Ratio: n.Ratio, First: n.First, Second: second}, true
		}
	}
	return t, false
}
