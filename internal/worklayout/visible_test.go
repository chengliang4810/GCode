package worklayout

import "testing"

func TestVisibleKeepsFocusAndStableNeighbors(t *testing.T) {
	leaf := func(id PaneID) Tree { return &Leaf{ID: id, Kind: PaneKindSession} }
	pair := func(a, b Tree) Tree { return &Split{Axis: AxisHorizontal, Ratio: .5, First: a, Second: b} }
	a, b, d, e := leaf("A"), leaf("B"), leaf("C"), leaf("D")
	tree := pair(pair(a, b), pair(d, e))
	c := DefaultConstraints()
	ids := func(tree Tree) string {
		out := ""
		for _, l := range Leaves(tree) {
			out += string(l.ID)
		}
		return out
	}
	for _, tc := range []struct {
		w     float64
		prior Tree
		want  string
	}{{1440, nil, "ABCD"}, {1080, nil, "ABC"}, {720, nil, "AB"}, {720, pair(b, d), "BC"}, {360, nil, "B"}, {160, nil, "B"}} {
		c.Area = Rect{W: tc.w, H: 300}
		if got := ids(Visible(tree, "B", tc.prior, c)); got != tc.want {
			t.Fatalf("width %v got %s want %s", tc.w, got, tc.want)
		}
	}
	c.Area = Rect{W: 800, H: 300}
	c.Visible = Visible(tree, "B", pair(b, d), c)
	moved, ok := Reorder(tree, "B", "C", c)
	if !ok || ids(moved) != "ACBD" {
		t.Fatal("hidden slots changed", ids(moved))
	}
	c.Visible = Visible(tree, "B", pair(a, b), c)
	resized := SetVisibleRatio(tree, c.Visible, nil, .54).(*Split)
	if resized.Ratio != .5 || resized.First.(*Split).Ratio != .54 || tree.(*Split).First.(*Split).Ratio != .5 {
		t.Fatal("wrong seam updated")
	}
	mixed := pair(a, &Split{Axis: AxisVertical, Ratio: .5, First: b, Second: d})
	c = DefaultConstraints()
	c.Area = Rect{W: 360, H: 600}
	if got := ids(Visible(mixed, "C", nil, c)); got != "BC" {
		t.Fatal(got)
	}
	c.Area = Rect{W: 1e6, H: 600}
	full := a
	for _, id := range "BCDEFGHIJ" {
		next, _, ok := SplitAt(full, "A", SideRight, Leaf{ID: PaneID(string(id)), Kind: PaneKindSession}, c)
		if ok != (id != 'J') {
			t.Fatalf("unexpected split %c %v", id, ok)
		}
		full = next
	}
}
