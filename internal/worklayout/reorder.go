package worklayout

import "slices"

// Reorder slides the intervening panes one position in reading order. The
// slots keep their ratios even in a nested tree. A large terminal cannot
// displace a smaller pane unless the destination can accommodate it.
func Reorder(tree Tree, source, target PaneID, c Constraints) (Tree, bool) {
	display := tree
	if c.Visible != nil {
		display = c.Visible
	}
	order := Leaves(display)
	from := slices.IndexFunc(order, func(l Leaf) bool { return l.ID == source })
	to := slices.IndexFunc(order, func(l Leaf) bool { return l.ID == target })
	if from < 0 || to < 0 || from == to {
		return tree, false
	}
	slots := Layout(display, c.Area)
	moved := order[from]
	order = slices.Delete(order, from, from+1)
	order = slices.Insert(order, to, moved)
	index := 0
	var place func(Tree) Tree
	place = func(node Tree) Tree {
		switch n := node.(type) {
		case *Leaf:
			if _, shown := slots[n.ID]; !shown {
				return n
			}
			leaf := order[index]
			index++
			if n.ID == leaf.ID {
				return n
			}
			box, minSize := slots[n.ID], c.MinSize(leaf.Kind)
			if box.W < minSize.W || box.H < minSize.H {
				return nil
			}
			return &leaf
		case *Split:
			first, second := place(n.First), place(n.Second)
			if first == nil || second == nil {
				return nil
			}
			if first == n.First && second == n.Second {
				return n
			}
			return &Split{Axis: n.Axis, Ratio: n.Ratio, First: first, Second: second}
		}
		return nil
	}
	next := place(tree)
	if next == nil {
		return tree, false
	}
	return next, true
}

// Move places source on a side of target. When the two already divide a
// common parent along that axis, keep the user's split ratio.
func Move(tree Tree, source, target PaneID, side Side, c Constraints) (Tree, bool) {
	leaf, ok := findLeaf(tree, source)
	if !ok || source == target || source == "" || target == "" {
		return tree, false
	}
	if first, ok := siblingOrder(tree, source, target, side.Axis()); ok {
		before := side == SideLeft || side == SideTop
		if before == first {
			return tree, true
		}
		return Reorder(tree, source, target, c)
	}
	if c.Visible != nil {
		c.Visible = Close(c.Visible, source)
	}
	next, _, ok := SplitAt(Close(tree, source), target, side, leaf, c)
	if !ok {
		return tree, false
	}
	return next, true
}

func siblingOrder(tree Tree, source, target PaneID, axis Axis) (sourceFirst, found bool) {
	node, ok := tree.(*Split)
	if !ok {
		return false, false
	}
	left, lok := node.First.(*Leaf)
	right, rok := node.Second.(*Leaf)
	if lok && rok {
		if node.Axis != axis {
			return false, false
		}
		return left.ID == source, left.ID == source && right.ID == target || left.ID == target && right.ID == source
	}
	if first, ok := siblingOrder(node.First, source, target, axis); ok {
		return first, true
	}
	return siblingOrder(node.Second, source, target, axis)
}
