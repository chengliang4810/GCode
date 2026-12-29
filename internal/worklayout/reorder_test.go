package worklayout

import (
	"slices"
	"testing"
)

func TestReorderKeepsNestedSlotsAndMovesInterveningLeaves(t *testing.T) {
	a, b := leafNode("a", PaneKindSession), leafNode("b", PaneKindTerminal)
	c, d := leafNode("c", PaneKindSession), leafNode("d", PaneKindWorkspace)
	tree := splitNode(AxisHorizontal, .43, splitNode(AxisVertical, .55, a, b), splitNode(AxisVertical, .42, c, d))
	limits := DefaultConstraints()
	limits.Area = Rect{X: 8, Y: 44, W: 1600, H: 900}
	slots := Layout(tree, limits.Area)
	original := Leaves(tree)
	for _, tc := range []struct {
		source, target PaneID
		want           []Leaf
	}{
		{"a", "b", []Leaf{*b, *a, *c, *d}},
		{"a", "c", []Leaf{*b, *c, *a, *d}},
		{"b", "d", []Leaf{*a, *c, *d, *b}},
		{"d", "a", []Leaf{*d, *a, *b, *c}},
	} {
		next, ok := Reorder(tree, tc.source, tc.target, limits)
		if !ok || !slices.Equal(Leaves(next), tc.want) || !slices.Equal(Leaves(tree), original) {
			t.Fatalf("move %s → %s: got %v, original %v", tc.source, tc.target, Leaves(next), Leaves(tree))
		}
		boxes := Layout(next, limits.Area)
		for i, leaf := range tc.want {
			if !sameRect(boxes[leaf.ID], slots[original[i].ID]) {
				t.Fatalf("%s in slot %d: %+v, want %+v", leaf.ID, i, boxes[leaf.ID], slots[original[i].ID])
			}
		}
		if tc.target == "b" && next.(*Split).Second != tree.Second {
			t.Fatal("unaffected branch was rebuilt")
		}
		oldIndex := slices.IndexFunc(original, func(l Leaf) bool { return l.ID == tc.source })
		restored, ok := Reorder(next, tc.source, tc.want[oldIndex].ID, limits)
		if !ok || !slices.Equal(Leaves(restored), original) {
			t.Fatal("reverse move did not restore original order")
		}
	}
}

func TestMoveKeepsTheRatioBetweenSiblings(t *testing.T) {
	limits := DefaultConstraints()
	limits.Area = Rect{W: 1400, H: 800}
	pair := splitNode(AxisHorizontal, .35, leafNode("left", PaneKindSession), leafNode("right", PaneKindSession))
	tree := splitNode(AxisVertical, .5, pair, leafNode("other", PaneKindSession))
	if same, ok := Move(tree, "left", "right", SideLeft, limits); !ok || same != tree {
		t.Fatal("already adjacent: a no-op changed the ratio or identity")
	}
	moved, ok := Move(tree, "left", "right", SideRight, limits)
	if !ok || moved.(*Split).First.(*Split).Ratio != .35 || Leaves(moved)[0].ID != "right" || Leaves(moved)[2].ID != "other" {
		t.Fatal("moving a sibling reset a divider")
	}
	for _, id := range []PaneID{"left", "missing", ""} {
		if got, ok := Move(tree, "left", id, SideBottom, limits); ok || got != tree {
			t.Fatal("invalid target removed a card")
		}
	}
	if got, ok := Move(tree, "left", "right", SideBottom, limits); ok || got != tree {
		t.Fatal("allowed a split below the height floor")
	}
}

func TestReorderRejectsMissingPanesAndTerminalClipping(t *testing.T) {
	limits := DefaultConstraints()
	limits.Area = Rect{W: 1000, H: 600}
	limits.CellWidth = 9
	tree := splitNode(AxisHorizontal, .4, leafNode("a", PaneKindSession), leafNode("b", PaneKindTerminal))
	for _, pair := range [][2]PaneID{{"a", "b"}, {"b", "a"}, {"a", "a"}, {"a", "missing"}, {"missing", "a"}} {
		if got, ok := Reorder(tree, pair[0], pair[1], limits); ok || got != tree {
			t.Fatalf("%v should leave the same tree", pair)
		}
	}
	limits.Area.W = 1350
	if _, ok := Reorder(tree, "b", "a", limits); !ok {
		t.Fatal("60 terminal columns must fit exactly")
	}
}
