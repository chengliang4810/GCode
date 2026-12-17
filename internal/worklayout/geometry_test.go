package worklayout

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) <= 1e-9 }

func nearSpan(got, want Span) bool {
	return near(got.Start, want.Start) && near(got.End, want.End)
}

type seamWant struct {
	vertical  bool
	pos       float64
	span      Span
	grip      Span
	crossings []float64
}

func assertSeams(t *testing.T, got []Seam, want []seamWant) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("Seams() returned %d seams %v, want %d", len(got), got, len(want))
	}
	for i, expectation := range want {
		seam := got[i]
		vertical, ok, pos, _, _ := seam.Line.orientation()
		if !ok || vertical != expectation.vertical || !near(pos, expectation.pos) {
			t.Fatalf("seam %d line = %+v, want vertical=%v pos=%v", i, seam.Line, expectation.vertical, expectation.pos)
		}
		segment := seam.Handle()
		if !segment.OK || !nearSpan(segment.Span, expectation.span) || !nearSpan(segment.Grip, expectation.grip) {
			t.Fatalf("seam %d handle = %+v, want span %+v grip %+v", i, segment, expectation.span, expectation.grip)
		}
		if len(seam.Crossings) != len(expectation.crossings) {
			t.Fatalf("seam %d crossings = %v, want %v", i, seam.Crossings, expectation.crossings)
		}
		for j, crossing := range seam.Crossings {
			if !near(crossing, expectation.crossings[j]) {
				t.Fatalf("seam %d crossings = %v, want %v", i, seam.Crossings, expectation.crossings)
			}
		}
	}
}

func TestSeamsAndHandlesAcrossLeafCounts(t *testing.T) {
	area := Rect{W: 1200, H: 800}
	for _, tc := range []struct {
		name string
		tree Tree
		want []seamWant
	}{
		{
			name: "one leaf has no seam",
			tree: leafNode("a", PaneKindSession),
			want: nil,
		},
		{
			name: "an empty tree has no seam",
			tree: nil,
			want: nil,
		},
		{
			name: "two leaves put the handle in the middle of the whole seam",
			tree: splitNode(AxisHorizontal, 0.5, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession)),
			want: []seamWant{{
				vertical: true,
				pos:      600,
				span:     Span{Start: 0, End: 800},
				grip:     Span{Start: 376, End: 424},
			}},
		},
		{
			name: "three leaves make a T whose seams both keep a handle",
			tree: splitNode(AxisHorizontal, 0.5, leafNode("a", PaneKindSession),
				splitNode(AxisVertical, 0.5, leafNode("b", PaneKindSession), leafNode("c", PaneKindSession))),
			want: []seamWant{
				{
					vertical:  true,
					pos:       600,
					span:      Span{Start: 0, End: 400},
					grip:      Span{Start: 176, End: 224},
					crossings: []float64{400},
				},
				{
					vertical: false,
					pos:      400,
					span:     Span{Start: 600, End: 1200},
					grip:     Span{Start: 876, End: 924},
				},
			},
		},
		{
			name: "four leaves make a cross that cuts both seams in half",
			tree: splitNode(AxisHorizontal, 0.5,
				splitNode(AxisVertical, 0.5, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession)),
				splitNode(AxisVertical, 0.5, leafNode("c", PaneKindTerminal), leafNode("d", PaneKindWorkspace))),
			want: []seamWant{
				{
					vertical:  true,
					pos:       600,
					span:      Span{Start: 0, End: 400},
					grip:      Span{Start: 176, End: 224},
					crossings: []float64{400},
				},
				{
					vertical: false,
					pos:      400,
					span:     Span{Start: 0, End: 600},
					grip:     Span{Start: 276, End: 324},
				},
				{
					vertical: false,
					pos:      400,
					span:     Span{Start: 600, End: 1200},
					grip:     Span{Start: 876, End: 924},
				},
			},
		},
		{
			name: "five leaves give the crossing seam its longest free part",
			tree: splitNode(AxisHorizontal, 0.5,
				splitNode(AxisVertical, 0.2, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession)),
				splitNode(AxisVertical, 0.3, leafNode("c", PaneKindSession), leafNode("d", PaneKindSession))),
			want: []seamWant{
				{
					vertical:  true,
					pos:       600,
					span:      Span{Start: 240, End: 800},
					grip:      Span{Start: 496, End: 544},
					crossings: []float64{160, 240},
				},
				{
					vertical: false,
					pos:      160,
					span:     Span{Start: 0, End: 600},
					grip:     Span{Start: 276, End: 324},
				},
				{
					vertical: false,
					pos:      240,
					span:     Span{Start: 600, End: 1200},
					grip:     Span{Start: 876, End: 924},
				},
			},
		},
		{
			name: "a stacked root behaves like the mirrored T",
			tree: splitNode(AxisVertical, 0.5, leafNode("a", PaneKindSession),
				splitNode(AxisHorizontal, 0.35, leafNode("b", PaneKindSession), leafNode("c", PaneKindSession))),
			want: []seamWant{
				{
					vertical:  false,
					pos:       400,
					span:      Span{Start: 420, End: 1200},
					grip:      Span{Start: 786, End: 834},
					crossings: []float64{420},
				},
				{
					vertical: true,
					pos:      420,
					span:     Span{Start: 400, End: 800},
					grip:     Span{Start: 576, End: 624},
				},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertSeams(t, Seams(tc.tree, area), tc.want)
		})
	}
}

func TestHandleSegmentKeepsTheGripInsideTheSpan(t *testing.T) {
	for _, tc := range []struct {
		name      string
		line      Line
		crossings []float64
		wantSpan  Span
		wantGrip  Span
		wantOK    bool
	}{
		{
			name:     "a bare vertical seam spans the whole line",
			line:     Line{From: Point{X: 600}, To: Point{X: 600, Y: 800}},
			wantSpan: Span{Start: 0, End: 800},
			wantGrip: Span{Start: 376, End: 424},
			wantOK:   true,
		},
		{
			name:     "a bare horizontal seam spans the whole line",
			line:     Line{From: Point{Y: 400}, To: Point{X: 1200, Y: 400}},
			wantSpan: Span{Start: 0, End: 1200},
			wantGrip: Span{Start: 576, End: 624},
			wantOK:   true,
		},
		{
			name:      "crossings outside the line are ignored and duplicates collapse",
			line:      Line{From: Point{X: 600}, To: Point{X: 600, Y: 800}},
			crossings: []float64{900, -5, 400, 400},
			wantSpan:  Span{Start: 0, End: 400},
			wantGrip:  Span{Start: 176, End: 224},
			wantOK:    true,
		},
		{
			name:     "a span shorter than the capsule is handed back whole",
			line:     Line{From: Point{X: 600}, To: Point{X: 600, Y: 30}},
			wantSpan: Span{Start: 0, End: 30},
			wantGrip: Span{Start: 0, End: 30},
			wantOK:   true,
		},
		{
			name:   "a collapsed seam has no handle",
			line:   Line{From: Point{X: 600}, To: Point{X: 600}},
			wantOK: false,
		},
		{
			name:   "a diagonal line is not a seam",
			line:   Line{From: Point{}, To: Point{X: 5, Y: 5}},
			wantOK: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			segment := HandleSegment(tc.line, tc.crossings)
			if segment.OK != tc.wantOK {
				t.Fatalf("HandleSegment() ok = %v, want %v", segment.OK, tc.wantOK)
			}
			if !tc.wantOK {
				return
			}
			if !nearSpan(segment.Span, tc.wantSpan) || !nearSpan(segment.Grip, tc.wantGrip) {
				t.Fatalf("HandleSegment() span = %+v grip = %+v, want %+v and %+v",
					segment.Span, segment.Grip, tc.wantSpan, tc.wantGrip)
			}
		})
	}
}

func TestSegmentHitIgnoresCrossingsAndEdgeSegments(t *testing.T) {
	tree := splitNode(AxisHorizontal, 0.5,
		splitNode(AxisVertical, 0.2, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession)),
		splitNode(AxisVertical, 0.3, leafNode("c", PaneKindSession), leafNode("d", PaneKindSession)))
	segment := Seams(tree, Rect{W: 1200, H: 800})[0].Handle()
	for _, tc := range []struct {
		name string
		at   float64
		want bool
	}{
		{name: "the capsule center responds", at: 520, want: true},
		{name: "the capsule start responds", at: 496, want: true},
		{name: "the capsule end responds", at: 544, want: true},
		{name: "a crossing point never responds", at: 240, want: false},
		{name: "another crossing point never responds", at: 160, want: false},
		{name: "the line start never responds", at: 0, want: false},
		{name: "the line end never responds", at: 800, want: false},
		{name: "outside the capsule never responds", at: 600, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := segment.Hit(tc.at); got != tc.want {
				t.Fatalf("Hit(%v) = %v, want %v", tc.at, got, tc.want)
			}
		})
	}
	if (Segment{}).Hit(0) {
		t.Fatal("a segment without a span responded")
	}
}

func TestDropZoneClassifiesBandsAndCenter(t *testing.T) {
	rect := Rect{X: 100, Y: 50, W: 1200, H: 800}
	for _, tc := range []struct {
		name string
		at   Point
		want Zone
	}{
		{name: "the middle is the center zone", at: Point{X: 700, Y: 450}, want: ZoneCenter},
		{name: "the left band is a left split", at: Point{X: 150, Y: 450}, want: ZoneLeft},
		{name: "the right band is a right split", at: Point{X: 1250, Y: 450}, want: ZoneRight},
		{name: "the top band is a top split", at: Point{X: 700, Y: 100}, want: ZoneTop},
		{name: "the bottom band is a bottom split", at: Point{X: 700, Y: 820}, want: ZoneBottom},
		{name: "the left band stops exactly at a quarter width", at: Point{X: 400, Y: 450}, want: ZoneCenter},
		{name: "the top band stops exactly at a quarter height", at: Point{X: 700, Y: 250}, want: ZoneCenter},
		{name: "a corner closer to the top prefers top", at: Point{X: 250, Y: 60}, want: ZoneTop},
		{name: "a corner closer to the left prefers left", at: Point{X: 110, Y: 150}, want: ZoneLeft},
		{name: "a pointer past the left edge clamps onto it", at: Point{X: 0, Y: 400}, want: ZoneLeft},
		{name: "a pointer past the bottom edge clamps onto it", at: Point{X: 700, Y: 900}, want: ZoneBottom},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := DropZone(rect, tc.at); got != tc.want {
				t.Fatalf("DropZone(%+v) = %v, want %v", tc.at, got, tc.want)
			}
		})
	}
}

func TestDropZoneSquareCornerTiePrefersTheLeftBand(t *testing.T) {
	if got := DropZone(Rect{W: 400, H: 400}, Point{X: 50, Y: 50}); got != ZoneLeft {
		t.Fatalf("tied corner = %v, want left", got)
	}
}

func TestDropZoneSmallLeafIsAllCenter(t *testing.T) {
	for _, tc := range []struct {
		name string
		rect Rect
		at   Point
	}{
		{name: "width below the middle minimum", rect: Rect{W: 300, H: 800}, at: Point{X: 10, Y: 400}},
		{name: "height below the middle minimum", rect: Rect{W: 1200, H: 240}, at: Point{X: 600, Y: 5}},
		{name: "the minimum session leaf has no bands", rect: Rect{W: 360, H: 280}, at: Point{X: 5, Y: 5}},
		{name: "an empty rect has no bands", rect: Rect{}, at: Point{X: 5, Y: 5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := DropZone(tc.rect, tc.at); got != ZoneCenter {
				t.Fatalf("DropZone(%+v, %+v) = %v, want center", tc.rect, tc.at, got)
			}
		})
	}
}

func TestZoneSideMatchesZone(t *testing.T) {
	for _, tc := range []struct {
		zone Zone
		side Side
		is   bool
	}{
		{zone: ZoneCenter},
		{zone: ZoneLeft, side: SideLeft, is: true},
		{zone: ZoneRight, side: SideRight, is: true},
		{zone: ZoneTop, side: SideTop, is: true},
		{zone: ZoneBottom, side: SideBottom, is: true},
	} {
		side, is := tc.zone.Side()
		if side != tc.side || is != tc.is {
			t.Fatalf("%v.Side() = %v, %v, want %v, %v", tc.zone, side, is, tc.side, tc.is)
		}
	}
	for side, axis := range map[Side]Axis{
		SideLeft:   AxisHorizontal,
		SideRight:  AxisHorizontal,
		SideTop:    AxisVertical,
		SideBottom: AxisVertical,
	} {
		if got := side.Axis(); got != axis {
			t.Fatalf("%v.Axis() = %v, want %v", side, got, axis)
		}
	}
}

func TestResolvedSeamsAreDeterministic(t *testing.T) {
	area := Rect{W: 1000, H: 600}
	tree := splitNode(AxisHorizontal, 0.5,
		splitNode(AxisVertical, 0.5, leafNode("a", PaneKindSession), leafNode("b", PaneKindSession)),
		leafNode("c", PaneKindSession))
	first := Seams(tree, area)
	second := Seams(tree, area)
	if len(first) != len(second) || len(first) != 2 {
		t.Fatalf("Seams() = %v and %v", first, second)
	}
	for i := range first {
		if !nearSpan(first[i].Handle().Grip, second[i].Handle().Grip) || len(first[i].Crossings) != len(second[i].Crossings) {
			t.Fatalf("Seams() is not deterministic: %v vs %v", first, second)
		}
	}
	if leaves := Leaves(tree); len(leaves) != 3 {
		t.Fatalf("Seams() changed the tree: %v", leaves)
	}
}
