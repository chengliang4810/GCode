// Package worklayout is the pure geometry layer of the workspace split tree
// specified by docs/workspace-split.md. It owns no UI state, imports no MyGo
// widgets and speaks only in logical points: relative ratios, rects, zones,
// seams and intents.
//
// The tree mirrors section 3: leaves carry a kind and an ID, splits carry an
// orientation, a relative ratio and two children. Ratios are never converted
// back into pixels, so window resizes, DPI changes and sidebar toggles re-derive
// geometry instead of accumulating drift.
//
// Callers own everything that is not geometry: pane IDs, tab contents, focus,
// persistence and rendering. This package answers three questions - where the
// leaves are (Layout), whether a drop can be honoured (SplitAt, DropZone) and
// what a drag payload means over a leaf (Resolve).
package worklayout

// PaneID identifies one leaf. It is stable across layout edits.
type PaneID string

// PaneKind is the payload a leaf shows (section 3).
type PaneKind int

const (
	// PaneKindSession is a conversation leaf; it is the only kind whose
	// composer accepts references.
	PaneKindSession PaneKind = iota
	// PaneKindTerminal is a terminal leaf; it also needs the column floor.
	PaneKindTerminal
	// PaneKindWorkspace is a workbench leaf (files, changes, history tabs).
	PaneKindWorkspace
)

// Axis is a split orientation.
type Axis int

const (
	// AxisHorizontal places the children side by side, first on the left.
	AxisHorizontal Axis = iota
	// AxisVertical stacks the children, first on top.
	AxisVertical
)

// Side is a drop direction or a split direction.
type Side int

const (
	SideLeft Side = iota
	SideRight
	SideTop
	SideBottom
)

// Other reports the axis that crosses this one.
func (a Axis) Other() Axis {
	if a == AxisHorizontal {
		return AxisVertical
	}
	return AxisHorizontal
}

// Axis reports the split orientation that produces this side.
func (s Side) Axis() Axis {
	switch s {
	case SideLeft, SideRight:
		return AxisHorizontal
	default:
		return AxisVertical
	}
}

// Tree is one node of the split tree: *Leaf, *Split, or nil for an empty tree.
type Tree interface{ treeNode() }

// Leaf is a single pane.
type Leaf struct {
	Kind PaneKind
	ID   PaneID
}

func (*Leaf) treeNode() {}

// Split divides its rect between First and Second. Ratio is the fraction the
// first child occupies along the axis, so it stays valid at any size.
type Split struct {
	Axis   Axis
	Ratio  float64
	First  Tree
	Second Tree
}

func (*Split) treeNode() {}

// Leaves lists the leaves in creation order (in-order walk), which is the order
// section 3 keeps stable when a sibling is promoted.
func Leaves(t Tree) []Leaf {
	var leaves []Leaf
	walkLeaves(t, &leaves)
	return leaves
}

func walkLeaves(t Tree, out *[]Leaf) {
	switch n := t.(type) {
	case *Leaf:
		*out = append(*out, *n)
	case *Split:
		walkLeaves(n.First, out)
		walkLeaves(n.Second, out)
	}
}

// Find reports the leaf with the given ID.
func findLeaf(t Tree, id PaneID) (Leaf, bool) {
	switch n := t.(type) {
	case *Leaf:
		if n.ID == id {
			return *n, true
		}
	case *Split:
		if leaf, ok := findLeaf(n.First, id); ok {
			return leaf, true
		}
		return findLeaf(n.Second, id)
	}
	return Leaf{}, false
}

// Close removes one leaf and promotes its sibling into the parent's slot.
// Nothing else moves: the sibling subtree fills the freed area, remaining leaves
// keep their order and their own ratios, and the closing split node disappears
// instead of leaving a pixel-shaped hole. Closing the last leaf returns nil.
func Close(t Tree, id PaneID) Tree {
	next, _ := closeLeaf(t, id)
	return next
}

func closeLeaf(t Tree, id PaneID) (Tree, bool) {
	switch n := t.(type) {
	case *Leaf:
		if n.ID != id {
			return n, false
		}
		return nil, true
	case *Split:
		first, firstClosed := closeLeaf(n.First, id)
		second, secondClosed := closeLeaf(n.Second, id)
		if !firstClosed && !secondClosed {
			return n, false
		}
		if first == nil && second == nil {
			return nil, true
		}
		if first == nil {
			return second, true
		}
		if second == nil {
			return first, true
		}
		return &Split{Axis: n.Axis, Ratio: n.Ratio, First: first, Second: second}, true
	}
	return nil, false
}
