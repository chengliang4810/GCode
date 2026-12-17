package worklayout

import (
	"math"
	"testing"
)

// splitTree builds a two-leaf tree of the given axis and ratio.
func splitTree(axis Axis, ratio float64) Tree {
	return &Split{
		Axis:   axis,
		Ratio:  ratio,
		First:  &Leaf{Kind: PaneKindSession, ID: "a"},
		Second: &Leaf{Kind: PaneKindSession, ID: "b"},
	}
}

// nestedTree is a T: the root splits side by side, and the right side stacks.
func nestedTree() Tree {
	return &Split{
		Axis:  AxisHorizontal,
		Ratio: .5,
		First: &Leaf{Kind: PaneKindSession, ID: "a"},
		Second: &Split{
			Axis:   AxisVertical,
			Ratio:  .5,
			First:  &Leaf{Kind: PaneKindSession, ID: "b"},
			Second: &Leaf{Kind: PaneKindTerminal, ID: "c"},
		},
	}
}

func TestSeamCarriesThePathOfItsSplit(t *testing.T) {
	area := Rect{W: 1200, H: 800}
	seams := Seams(nestedTree(), area)
	if len(seams) != 2 {
		t.Fatalf("seams = %d, want 2", len(seams))
	}
	// The tree declares its own divider before its children's, so the root
	// seam comes first with an empty path.
	if len(seams[0].Path) != 0 {
		t.Fatalf("root seam path = %v, want empty", seams[0].Path)
	}
	if len(seams[1].Path) != 1 || seams[1].Path[0] != 1 {
		t.Fatalf("inner seam path = %v, want [1]", seams[1].Path)
	}
	// The path must be the split that actually drew the line: moving the ratio
	// of the path must move that line.
	moved := SetRatio(nestedTree(), seams[1].Path, .25)
	if got, want := Seams(moved, area)[1].Line.From.Y, 200.0; math.Abs(got-want) > 1e-9 {
		t.Fatalf("moving the inner ratio put the seam at %g, want %g", got, want)
	}
}

func TestRatioLimitsFollowTheMinimums(t *testing.T) {
	area := Rect{W: 1200, H: 800}
	low, high, ok := RatioLimits(splitTree(AxisHorizontal, .5), area, nil, DefaultConstraints())
	if !ok {
		t.Fatal("a 1200 wide two-leaf split has no limits")
	}
	if want := 360.0 / 1200; math.Abs(low-want) > 1e-9 {
		t.Fatalf("low = %g, want %g", low, want)
	}
	if want := 1 - 360.0/1200; math.Abs(high-want) > 1e-9 {
		t.Fatalf("high = %g, want %g", high, want)
	}
	// A split too short across its axis cannot be laid out at any ratio.
	if _, _, ok := RatioLimits(splitTree(AxisHorizontal, .5), Rect{W: 1200, H: 200}, nil, DefaultConstraints()); ok {
		t.Fatal("a 200 high side-by-side split accepted limits")
	}
	// A leaf that cannot fit at all has no limits either: 600 wide cannot
	// hold two conversation leaves at 360.
	if _, _, ok := RatioLimits(splitTree(AxisHorizontal, .5), Rect{W: 600, H: 800}, nil, DefaultConstraints()); ok {
		t.Fatal("a 600 wide split accepted limits")
	}
}

func TestRatioLimitsUseTheWholeSubtreeFloor(t *testing.T) {
	// Three leaves side by side: 1080 points hold all three at 360.
	tree := &Split{
		Axis: AxisHorizontal, Ratio: 1.0 / 3,
		First: &Leaf{Kind: PaneKindSession, ID: "a"},
		Second: &Split{
			Axis:   AxisHorizontal,
			Ratio:  .5,
			First:  &Leaf{Kind: PaneKindSession, ID: "b"},
			Second: &Leaf{Kind: PaneKindSession, ID: "c"},
		},
	}
	area := Rect{W: 1080, H: 800}
	low, high, ok := RatioLimits(tree, area, nil, DefaultConstraints())
	if !ok {
		t.Fatal("1080 holds three 360 leaves")
	}
	if want := 360.0 / 1080; math.Abs(low-want) > 1e-9 {
		t.Fatalf("low = %g, want %g", low, want)
	}
	// The second side needs two leaves: 720 of 1080.
	if want := 1 - 720.0/1080; math.Abs(high-want) > 1e-9 {
		t.Fatalf("high = %g, want %g", high, want)
	}
	if MinExtent(tree, AxisHorizontal, DefaultConstraints()) != 1080 {
		t.Fatalf("floor = %g, want 1080", MinExtent(tree, AxisHorizontal, DefaultConstraints()))
	}
}

func TestSetRatioRebuildsOnlyThePath(t *testing.T) {
	original := nestedTree()
	root := original.(*Split)
	moved := SetRatio(original, Path{1}, .3).(*Split)
	if root.Second.(*Split).Ratio != .5 {
		t.Fatal("SetRatio changed the tree it was given")
	}
	if moved.First != root.First {
		t.Fatal("SetRatio copied a subtree it did not touch")
	}
	if got := moved.Second.(*Split).Ratio; math.Abs(got-.3) > 1e-12 {
		t.Fatalf("ratio = %g, want .3", got)
	}
	// An unknown path leaves the tree as it was.
	if SetRatio(original, Path{7}, .3) != original {
		t.Fatal("an unknown path rebuilt the tree")
	}
	// A leaf is not a split.
	leaf := &Leaf{ID: "only"}
	if SetRatio(leaf, nil, .3) != leaf {
		t.Fatal("SetRatio edited a leaf")
	}
}

func TestSetRatioClampsToTheUnitInterval(t *testing.T) {
	tree := splitTree(AxisHorizontal, .5)
	for _, ratio := range []float64{-1, 2, math.NaN()} {
		moved := SetRatio(tree, nil, ratio)
		got := moved.(*Split).Ratio
		if got < 0 || got > 1 {
			t.Fatalf("ratio %v became %g", ratio, got)
		}
	}
	// Clamping keeps the leaves tiling the area: the widths still sum to the
	// original, and no leaf has a negative extent.
	rects := Layout(SetRatio(tree, nil, 4), Rect{W: 100, H: 100})
	for _, rect := range rects {
		if rect.W < 0 || rect.H < 0 {
			t.Fatalf("clamped ratio left a negative rect %+v", rect)
		}
	}
	if rects["a"].W+rects["b"].W != 100 {
		t.Fatalf("widths %g + %g do not tile 100", rects["a"].W, rects["b"].W)
	}
}
