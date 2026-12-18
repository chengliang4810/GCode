package worklayout

import "testing"

func TestSplitAtHonoursMinimumSizesAndPercent(t *testing.T) {
	session := func(id string) *Leaf { return leafNode(id, PaneKindSession) }
	for _, tc := range []struct {
		name   string
		area   Rect
		tree   Tree
		target PaneID
		side   Side
		leaf   Leaf
		cell   float64
		wantOK bool
		want   map[PaneID]Rect
	}{
		{
			name:   "right appends the new pane after the target",
			area:   Rect{W: 1200, H: 800},
			tree:   session("a"),
			target: "a",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindSession, ID: "n"},
			wantOK: true,
			want:   map[PaneID]Rect{"a": {0, 0, 600, 800}, "n": {600, 0, 600, 800}},
		},
		{
			name:   "left puts the new pane first",
			area:   Rect{W: 1200, H: 800},
			tree:   session("a"),
			target: "a",
			side:   SideLeft,
			leaf:   Leaf{Kind: PaneKindSession, ID: "n"},
			wantOK: true,
			want:   map[PaneID]Rect{"n": {0, 0, 600, 800}, "a": {600, 0, 600, 800}},
		},
		{
			name:   "top puts the new pane above",
			area:   Rect{W: 1200, H: 800},
			tree:   session("a"),
			target: "a",
			side:   SideTop,
			leaf:   Leaf{Kind: PaneKindSession, ID: "n"},
			wantOK: true,
			want:   map[PaneID]Rect{"n": {0, 0, 1200, 400}, "a": {0, 400, 1200, 400}},
		},
		{
			name:   "bottom puts the new pane below",
			area:   Rect{W: 1200, H: 800},
			tree:   session("a"),
			target: "a",
			side:   SideBottom,
			leaf:   Leaf{Kind: PaneKindSession, ID: "n"},
			wantOK: true,
			want:   map[PaneID]Rect{"a": {0, 0, 1200, 400}, "n": {0, 400, 1200, 400}},
		},
		{
			name:   "twice the minimum still splits exactly in half",
			area:   Rect{W: 800, H: 800},
			tree:   session("a"),
			target: "a",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindSession, ID: "n"},
			wantOK: true,
			want:   map[PaneID]Rect{"a": {0, 0, 400, 800}, "n": {400, 0, 400, 800}},
		},
		{
			name:   "one point below two minimums is refused",
			area:   Rect{W: 700, H: 800},
			tree:   session("a"),
			target: "a",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindSession, ID: "n"},
			wantOK: false,
			want:   map[PaneID]Rect{"a": {0, 0, 700, 800}},
		},
		{
			name:   "the top side needs two minimum heights",
			area:   Rect{W: 1200, H: 500},
			tree:   session("a"),
			target: "a",
			side:   SideTop,
			leaf:   Leaf{Kind: PaneKindSession, ID: "n"},
			wantOK: false,
			want:   map[PaneID]Rect{"a": {0, 0, 1200, 500}},
		},
		{
			name:   "the exact cross floor still splits",
			area:   Rect{W: 1200, H: 280},
			tree:   session("a"),
			target: "a",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindSession, ID: "n"},
			wantOK: true,
			want:   map[PaneID]Rect{"a": {0, 0, 600, 280}, "n": {600, 0, 600, 280}},
		},
		{
			name:   "a narrow leaf cannot take a split across its height",
			area:   Rect{W: 1200, H: 250},
			tree:   session("a"),
			target: "a",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindSession, ID: "n"},
			wantOK: false,
			want:   map[PaneID]Rect{"a": {0, 0, 1200, 250}},
		},
		{
			name:   "a half that cannot hold the session is refused instead of squeezed",
			area:   Rect{W: 600, H: 800},
			tree:   leafNode("w", PaneKindWorkspace),
			target: "w",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindSession, ID: "n"},
			wantOK: false,
			want:   map[PaneID]Rect{"w": {0, 0, 600, 800}},
		},
		{
			name:   "a mixed session and workspace pair halves when both floors hold",
			area:   Rect{W: 720, H: 800},
			tree:   session("a"),
			target: "a",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindWorkspace, ID: "w"},
			wantOK: true,
			want:   map[PaneID]Rect{"a": {0, 0, 360, 800}, "w": {360, 0, 360, 800}},
		},
		{
			name:   "a mixed session and workspace pair under the session floor is refused",
			area:   Rect{W: 700, H: 800},
			tree:   session("a"),
			target: "a",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindWorkspace, ID: "w"},
			wantOK: false,
			want:   map[PaneID]Rect{"a": {0, 0, 700, 800}},
		},
		{
			name:   "a workspace pane beside a workspace pane still halves",
			area:   Rect{W: 500, H: 800},
			tree:   leafNode("w", PaneKindWorkspace),
			target: "w",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindWorkspace, ID: "n"},
			wantOK: true,
			want:   map[PaneID]Rect{"w": {0, 0, 250, 800}, "n": {250, 0, 250, 800}},
		},
		{
			name:   "terminal columns tighten the floor",
			area:   Rect{W: 900, H: 800},
			tree:   leafNode("t", PaneKindTerminal),
			target: "t",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindTerminal, ID: "n"},
			cell:   7.8,
			wantOK: false,
			want:   map[PaneID]Rect{"t": {0, 0, 900, 800}},
		},
		{
			name:   "terminal columns fit at twice their width",
			area:   Rect{W: 1000, H: 800},
			tree:   leafNode("t", PaneKindTerminal),
			target: "t",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindTerminal, ID: "n"},
			cell:   7.8,
			wantOK: true,
			want:   map[PaneID]Rect{"t": {0, 0, 500, 800}, "n": {500, 0, 500, 800}},
		},
		{
			name:   "a session target still owes the terminal its columns",
			area:   Rect{W: 900, H: 800},
			tree:   session("a"),
			target: "a",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindTerminal, ID: "n"},
			cell:   7.8,
			wantOK: false,
			want:   map[PaneID]Rect{"a": {0, 0, 900, 800}},
		},
		{
			name:   "a session target and a terminal half when the columns fit",
			area:   Rect{W: 1000, H: 800},
			tree:   session("a"),
			target: "a",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindTerminal, ID: "n"},
			cell:   7.8,
			wantOK: true,
			want:   map[PaneID]Rect{"a": {0, 0, 500, 800}, "n": {500, 0, 500, 800}},
		},
		{
			name:   "a nested target splits inside its own rect",
			area:   Rect{W: 1600, H: 1200},
			tree:   splitNode(AxisHorizontal, 0.5, session("a"), session("b")),
			target: "a",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindSession, ID: "n"},
			wantOK: true,
			want: map[PaneID]Rect{
				"a": {0, 0, 400, 1200},
				"n": {400, 0, 400, 1200},
				"b": {800, 0, 800, 1200},
			},
		},
		{
			name:   "a nested target below the floor is refused",
			area:   Rect{W: 1200, H: 800},
			tree:   splitNode(AxisHorizontal, 0.5, session("a"), session("b")),
			target: "b",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindSession, ID: "n"},
			wantOK: false,
			want:   map[PaneID]Rect{"a": {0, 0, 600, 800}, "b": {600, 0, 600, 800}},
		},
		{
			name:   "the target keeps its kind and position",
			area:   Rect{W: 2400, H: 800},
			tree:   splitNode(AxisHorizontal, 0.5, session("a"), leafNode("t", PaneKindTerminal)),
			target: "t",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindSession, ID: "n"},
			wantOK: true,
			want: map[PaneID]Rect{
				"a": {0, 0, 1200, 800},
				"t": {1200, 0, 600, 800},
				"n": {1800, 0, 600, 800},
			},
		},
		{
			name:   "an unknown target is refused",
			area:   Rect{W: 1200, H: 800},
			tree:   session("a"),
			target: "missing",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindSession, ID: "n"},
			wantOK: false,
			want:   map[PaneID]Rect{"a": {0, 0, 1200, 800}},
		},
		{
			name:   "a duplicate pane id is refused",
			area:   Rect{W: 1200, H: 800},
			tree:   session("a"),
			target: "a",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindSession, ID: "a"},
			wantOK: false,
			want:   map[PaneID]Rect{"a": {0, 0, 1200, 800}},
		},
		{
			name:   "an empty pane id is refused",
			area:   Rect{W: 1200, H: 800},
			tree:   session("a"),
			target: "a",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindSession},
			wantOK: false,
			want:   map[PaneID]Rect{"a": {0, 0, 1200, 800}},
		},
		{
			name:   "a zero area is refused",
			area:   Rect{},
			tree:   session("a"),
			target: "a",
			side:   SideRight,
			leaf:   Leaf{Kind: PaneKindSession, ID: "n"},
			wantOK: false,
			want:   map[PaneID]Rect{"a": {0, 0, 0, 0}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := DefaultConstraints()
			c.Area = tc.area
			c.CellWidth = tc.cell
			before := Layout(tc.tree, tc.area)
			result, inserted, ok := SplitAt(tc.tree, tc.target, tc.side, tc.leaf, c)
			if ok != tc.wantOK {
				t.Fatalf("SplitAt() ok = %v, want %v (layout %v)", ok, tc.wantOK, Layout(result, tc.area))
			}
			if !tc.wantOK {
				if result != tc.tree {
					t.Fatalf("a refused split returned a new tree")
				}
				if inserted != (Leaf{}) {
					t.Fatalf("a refused split returned leaf %v", inserted)
				}
			} else if inserted != tc.leaf {
				t.Fatalf("inserted leaf = %v, want %v", inserted, tc.leaf)
			}
			assertLayout(t, Layout(result, tc.area), tc.want)
			assertLayout(t, Layout(tc.tree, tc.area), before)
			if leaves := Leaves(tc.tree); len(leaves) != len(before) {
				t.Fatalf("SplitAt() changed the caller's tree: %v", leaves)
			}
		})
	}
}

func TestSplitAtPreservesUntouchedSubtrees(t *testing.T) {
	area := Rect{W: 1600, H: 1200}
	tree := splitNode(AxisHorizontal, 0.5, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession))
	c := DefaultConstraints()
	c.Area = area
	result, inserted, ok := SplitAt(tree, "a", SideBottom, Leaf{Kind: PaneKindTerminal, ID: "n"}, c)
	if !ok || inserted.ID != "n" {
		t.Fatalf("SplitAt() = %v, %v, want n", inserted, ok)
	}
	rects := Layout(result, area)
	if rects["b"] != (Rect{X: 800, W: 800, H: 1200}) {
		t.Fatalf("untouched leaf b = %+v, want its original rect", rects["b"])
	}
	if leaves := Leaves(result); len(leaves) != 3 || leaves[2].ID != "b" {
		t.Fatalf("leaves = %v, want a, n, b in creation order", leaves)
	}
}
