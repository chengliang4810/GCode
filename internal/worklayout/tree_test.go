package worklayout

import (
	"math"
	"testing"
)

func leafNode(id string, kind PaneKind) *Leaf {
	return &Leaf{Kind: kind, ID: PaneID(id)}
}

func splitNode(axis Axis, ratio float64, first, second Tree) *Split {
	return &Split{Axis: axis, Ratio: ratio, First: first, Second: second}
}

func sameRect(a, b Rect) bool {
	const epsilon = 1e-9
	return math.Abs(a.X-b.X) <= epsilon &&
		math.Abs(a.Y-b.Y) <= epsilon &&
		math.Abs(a.W-b.W) <= epsilon &&
		math.Abs(a.H-b.H) <= epsilon
}

func assertLayout(t *testing.T, got map[PaneID]Rect, want map[PaneID]Rect) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("layout has %d leaves %v, want %d %v", len(got), got, len(want), want)
	}
	for id, rect := range want {
		result, ok := got[id]
		if !ok {
			t.Fatalf("layout is missing leaf %q: %v", id, got)
		}
		if !sameRect(result, rect) {
			t.Fatalf("leaf %q rect = %+v, want %+v", id, result, rect)
		}
	}
}

func TestLayoutTilesTheAreaWithRelativeRatios(t *testing.T) {
	square := Rect{W: 1000, H: 600}
	for _, tc := range []struct {
		name string
		area Rect
		tree Tree
		want map[PaneID]Rect
	}{
		{
			name: "empty tree",
			area: square,
			tree: nil,
			want: map[PaneID]Rect{},
		},
		{
			name: "single leaf is the regression baseline",
			area: square,
			tree: leafNode("a", PaneKindSession),
			want: map[PaneID]Rect{"a": {0, 0, 1000, 600}},
		},
		{
			name: "horizontal split halves columns",
			area: square,
			tree: splitNode(AxisHorizontal, 0.5, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession)),
			want: map[PaneID]Rect{"a": {0, 0, 500, 600}, "b": {500, 0, 500, 600}},
		},
		{
			name: "vertical split halves rows",
			area: square,
			tree: splitNode(AxisVertical, 0.5, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession)),
			want: map[PaneID]Rect{"a": {0, 0, 1000, 300}, "b": {0, 300, 1000, 300}},
		},
		{
			name: "nested ratios stay relative to the parent rect",
			area: square,
			tree: splitNode(AxisHorizontal, 0.3,
				leafNode("a", PaneKindSession),
				splitNode(AxisVertical, 0.4, leafNode("b", PaneKindSession), leafNode("c", PaneKindSession))),
			want: map[PaneID]Rect{"a": {0, 0, 300, 600}, "b": {300, 0, 700, 240}, "c": {300, 240, 700, 360}},
		},
		{
			name: "ratio zero keeps a visible zero-width leaf",
			area: square,
			tree: splitNode(AxisHorizontal, 0, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession)),
			want: map[PaneID]Rect{"a": {0, 0, 0, 600}, "b": {0, 0, 1000, 600}},
		},
		{
			name: "ratio one keeps a visible zero-width leaf",
			area: square,
			tree: splitNode(AxisHorizontal, 1, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession)),
			want: map[PaneID]Rect{"a": {0, 0, 1000, 600}, "b": {1000, 0, 0, 600}},
		},
		{
			name: "negative ratio clamps to zero",
			area: square,
			tree: splitNode(AxisHorizontal, -0.4, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession)),
			want: map[PaneID]Rect{"a": {0, 0, 0, 600}, "b": {0, 0, 1000, 600}},
		},
		{
			name: "ratio above one clamps to one",
			area: square,
			tree: splitNode(AxisVertical, 1.4, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession)),
			want: map[PaneID]Rect{"a": {0, 0, 1000, 600}, "b": {0, 600, 1000, 0}},
		},
		{
			name: "NaN ratio becomes an even split",
			area: square,
			tree: splitNode(AxisHorizontal, math.NaN(), leafNode("a", PaneKindSession), leafNode("b", PaneKindSession)),
			want: map[PaneID]Rect{"a": {0, 0, 500, 600}, "b": {500, 0, 500, 600}},
		},
		{
			name: "fractional area keeps the sum exact",
			area: Rect{X: 0.1, Y: 0.2, W: 0.3, H: 0.4},
			tree: splitNode(AxisHorizontal, 1.0/3.0, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession)),
			want: map[PaneID]Rect{"a": {0.1, 0.2, 0.1, 0.4}, "b": {0.2, 0.2, 0.2, 0.4}},
		},
		{
			name: "zero area stays degenerate instead of panicking",
			area: Rect{},
			tree: splitNode(AxisVertical, 0.5, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession)),
			want: map[PaneID]Rect{"a": {0, 0, 0, 0}, "b": {0, 0, 0, 0}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertLayout(t, Layout(tc.tree, tc.area), tc.want)
		})
	}
}

func TestLayoutLeavesTheTreeUntouched(t *testing.T) {
	tree := splitNode(AxisHorizontal, 0.4, leafNode("a", PaneKindSession), leafNode("b", PaneKindTerminal))
	before := Leaves(tree)
	Layout(tree, Rect{W: 1200, H: 800})
	if got := Leaves(tree); len(got) != len(before) || got[0] != before[0] || got[1] != before[1] {
		t.Fatalf("layout changed the tree: %v -> %v", before, got)
	}
}

func TestLeavesFollowCreationOrder(t *testing.T) {
	tree := splitNode(AxisHorizontal, 0.5,
		splitNode(AxisVertical, 0.5, leafNode("a", PaneKindSession), leafNode("b", PaneKindTerminal)),
		leafNode("c", PaneKindWorkspace))
	want := []Leaf{{Kind: PaneKindSession, ID: "a"}, {Kind: PaneKindTerminal, ID: "b"}, {Kind: PaneKindWorkspace, ID: "c"}}
	got := Leaves(tree)
	if len(got) != len(want) {
		t.Fatalf("Leaves() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Leaves()[%d] = %v, want %v", i, got[i], want[i])
		}
	}
	if leaves := Leaves(nil); leaves != nil {
		t.Fatalf("Leaves(nil) = %v, want nil", leaves)
	}
}

func TestClosePromotesTheSiblingWithoutReordering(t *testing.T) {
	area := Rect{W: 1200, H: 800}
	four := func() Tree {
		return splitNode(AxisHorizontal, 0.5,
			splitNode(AxisVertical, 0.5, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession)),
			splitNode(AxisVertical, 0.5, leafNode("c", PaneKindTerminal), leafNode("d", PaneKindWorkspace)))
	}
	for _, tc := range []struct {
		name   string
		closed PaneID
		want   map[PaneID]Rect
		order  []PaneID
	}{
		{
			name:   "closing the upper half of the first column lifts its sibling",
			closed: "b",
			want: map[PaneID]Rect{
				"a": {0, 0, 600, 800},
				"c": {600, 0, 600, 400},
				"d": {600, 400, 600, 400},
			},
			order: []PaneID{"a", "c", "d"},
		},
		{
			name:   "closing the upper half of the second column keeps the rest in place",
			closed: "c",
			want: map[PaneID]Rect{
				"a": {0, 0, 600, 400},
				"b": {0, 400, 600, 400},
				"d": {600, 0, 600, 800},
			},
			order: []PaneID{"a", "b", "d"},
		},
		{
			name:   "closing the last leaf of the first column promotes the second column subtree",
			closed: "a",
			want: map[PaneID]Rect{
				"b": {0, 0, 600, 800},
				"c": {600, 0, 600, 400},
				"d": {600, 400, 600, 400},
			},
			order: []PaneID{"b", "c", "d"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := four()
			result := Close(before, tc.closed)
			assertLayout(t, Layout(result, area), tc.want)
			var order []PaneID
			for _, leaf := range Leaves(result) {
				order = append(order, leaf.ID)
			}
			if len(order) != len(tc.order) {
				t.Fatalf("remaining leaves = %v, want %v", order, tc.order)
			}
			for i := range tc.order {
				if order[i] != tc.order[i] {
					t.Fatalf("remaining leaves = %v, want %v", order, tc.order)
				}
			}
			if leaves := Leaves(before); len(leaves) != 4 {
				t.Fatalf("Close() changed the caller's tree: %v", leaves)
			}
		})
	}
}

func TestCloseKeepsTheSurvivingRatios(t *testing.T) {
	area := Rect{W: 800, H: 600}
	tree := splitNode(AxisVertical, 0.7, leafNode("a", PaneKindSession),
		splitNode(AxisHorizontal, 0.5, leafNode("b", PaneKindSession), leafNode("c", PaneKindSession)))
	result := Close(tree, "b")
	assertLayout(t, Layout(result, area), map[PaneID]Rect{
		"a": {0, 0, 800, 420},
		"c": {0, 420, 800, 180},
	})
	if leaves := Leaves(result); len(leaves) != 2 || leaves[1].ID != "c" {
		t.Fatalf("leaves = %v, want a then c", leaves)
	}
}

func TestCloseHandlesEmptyAndMissingLeaves(t *testing.T) {
	if result := Close(nil, "a"); result != nil {
		t.Fatalf("Close(nil) = %v, want nil", result)
	}
	single := leafNode("a", PaneKindSession)
	if result := Close(single, "a"); result != nil {
		t.Fatalf("closing the last leaf = %v, want nil", result)
	}
	tree := splitNode(AxisHorizontal, 0.5, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession))
	if result := Close(tree, "missing"); result != tree {
		t.Fatalf("closing an unknown leaf returned a new tree")
	}
}

func TestCloseOneLeafAtATimeEndsEmpty(t *testing.T) {
	area := Rect{W: 1000, H: 600}
	ids := []PaneID{"a", "b", "c", "d"}
	tree := Tree(splitNode(AxisHorizontal, 0.5,
		splitNode(AxisVertical, 0.5, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession)),
		splitNode(AxisVertical, 0.5, leafNode("c", PaneKindSession), leafNode("d", PaneKindSession))))
	for i, id := range ids {
		tree = Close(tree, id)
		if got := len(Leaves(tree)); got != len(ids)-1-i {
			t.Fatalf("after closing %q %d leaves remain, want %d", id, got, len(ids)-1-i)
		}
	}
	if leaves := Leaves(tree); leaves != nil {
		t.Fatalf("closing every leaf left %v", leaves)
	}
	assertLayout(t, Layout(tree, area), map[PaneID]Rect{})
}
