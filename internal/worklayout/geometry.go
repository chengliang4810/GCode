package worklayout

import (
	"math"
	"slices"
)

// Rect is a leaf rectangle in logical points.
type Rect struct {
	X, Y, W, H float64
}

// Right is the exclusive right edge.
func (r Rect) Right() float64 { return r.X + r.W }

// Bottom is the exclusive bottom edge.
func (r Rect) Bottom() float64 { return r.Y + r.H }

// Along reports the extent on the split axis.
func (r Rect) Along(axis Axis) float64 {
	if axis == AxisHorizontal {
		return r.W
	}
	return r.H
}

// Across reports the extent perpendicular to the split axis.
func (r Rect) Across(axis Axis) float64 {
	if axis == AxisHorizontal {
		return r.H
	}
	return r.W
}

// Size is a minimum leaf extent in logical points.
type Size struct{ W, H float64 }

func (s Size) along(axis Axis) float64 {
	if axis == AxisHorizontal {
		return s.W
	}
	return s.H
}

func (s Size) across(axis Axis) float64 {
	if axis == AxisHorizontal {
		return s.H
	}
	return s.W
}

// Point is a pointer position in logical points.
type Point struct{ X, Y float64 }

// Zone is the drop region inside one leaf (section 6).
type Zone int

const (
	// ZoneCenter is the reference and move area.
	ZoneCenter Zone = iota
	ZoneLeft
	ZoneRight
	ZoneTop
	ZoneBottom
)

// Side reports the split direction of a band zone. The center zone has none.
func (z Zone) Side() (Side, bool) {
	switch z {
	case ZoneLeft:
		return SideLeft, true
	case ZoneRight:
		return SideRight, true
	case ZoneTop:
		return SideTop, true
	case ZoneBottom:
		return SideBottom, true
	}
	return 0, false
}

// DropZone classifies a pointer position inside a leaf rect using the documented
// defaults.
func DropZone(rect Rect, at Point) Zone {
	return DefaultConstraints().Zone(rect, at)
}

// Zone classifies a pointer position inside a leaf rect (section 6).
//
// A position inside the outer quarter band on any side is a split target. When
// two bands meet in a corner the closer edge wins, measured relative to its own
// band width so the four corners close in. A leaf whose center area cannot reach
// the middle-zone minimum has no bands at all: the whole leaf is a center target,
// so a cramped leaf only accepts references.
func (c Constraints) Zone(rect Rect, at Point) Zone {
	if rect.W <= 0 || rect.H <= 0 {
		return ZoneCenter
	}
	at.X = min(max(at.X, rect.X), rect.Right())
	at.Y = min(max(at.Y, rect.Y), rect.Bottom())
	bandW := rect.W * c.EdgeBand
	bandH := rect.H * c.EdgeBand
	if bandW <= 0 || bandH <= 0 {
		return ZoneCenter
	}
	if rect.W-2*bandW < c.MiddleZone || rect.H-2*bandH < c.MiddleZone {
		return ZoneCenter
	}
	type candidate struct {
		zone     Zone
		distance float64
	}
	var candidates []candidate
	if at.X-rect.X < bandW {
		candidates = append(candidates, candidate{ZoneLeft, (at.X - rect.X) / bandW})
	}
	if rect.Right()-at.X < bandW {
		candidates = append(candidates, candidate{ZoneRight, (rect.Right() - at.X) / bandW})
	}
	if at.Y-rect.Y < bandH {
		candidates = append(candidates, candidate{ZoneTop, (at.Y - rect.Y) / bandH})
	}
	if rect.Bottom()-at.Y < bandH {
		candidates = append(candidates, candidate{ZoneBottom, (rect.Bottom() - at.Y) / bandH})
	}
	if len(candidates) == 0 {
		return ZoneCenter
	}
	// Ties keep the first candidate, which is the documented left/right/top/bottom order.
	best := candidates[0]
	for _, other := range candidates[1:] {
		if other.distance < best.distance {
			best = other
		}
	}
	return best.zone
}

// Line is an axis-aligned seam segment between two leaves (section 4): its two
// endpoints share either X (a vertical seam) or Y (a horizontal seam).
type Line struct{ From, To Point }

// orientation reports whether the seam runs vertically, its constant coordinate
// and the range it spans.
func (l Line) orientation() (vertical, ok bool, pos, start, end float64) {
	switch {
	case l.From.X == l.To.X && l.From.Y != l.To.Y:
		return true, true, l.From.X, min(l.From.Y, l.To.Y), max(l.From.Y, l.To.Y)
	case l.From.Y == l.To.Y && l.From.X != l.To.X:
		return false, true, l.From.Y, min(l.From.X, l.To.X), max(l.From.X, l.To.X)
	}
	return false, false, 0, 0, 0
}

// Span is an interval along the seam's varying coordinate.
type Span struct{ Start, End float64 }

// Len is the interval length.
func (s Span) Len() float64 { return s.End - s.Start }

// Mid is the interval center.
func (s Span) Mid() float64 { return (s.Start + s.End) / 2 }

// Segment is the seam handle: a capsule centered in the middle of the longest
// crossing-free part of the seam. OK reports that such a part exists; a seam
// without one never responds.
type Segment struct {
	Line      Line
	Span      Span
	Grip      Span
	Crossings []float64
	OK        bool
}

// HandleSegment places the seam handle (section 4). Crossings cut the seam into
// parts; the handle sits in the middle of the longest part, so a T seam lands in
// the longer half and a cross seam lands in a long half on each line instead of
// on the crossing point itself.
func HandleSegment(line Line, crossings []float64) Segment {
	segment := Segment{Line: line}
	_, ok, _, start, end := line.orientation()
	if !ok {
		return segment
	}
	segment.Crossings = interior(start, end, crossings)
	spans := spansBetween(start, end, segment.Crossings)
	best := spans[0]
	for _, span := range spans[1:] {
		if span.Len() > best.Len() {
			best = span
		}
	}
	segment.Span = best
	segment.Grip = gripAt(best)
	segment.OK = best.Len() > 0
	return segment
}

// DragSpan leaves room for the perpendicular splitter at either endpoint.
// The painted grip stays small while the border remains easy to grab.
func (s Segment) DragSpan() Span {
	if !s.OK {
		return Span{}
	}
	inset := min(float64(HandleHitPoints)/2, s.Span.Len()/4)
	return Span{Start: s.Span.Start + inset, End: s.Span.End - inset}
}

// Hit checks the usable part of the border along its axis.
func (s Segment) Hit(at float64) bool {
	if !s.OK {
		return false
	}
	for _, crossing := range s.Crossings {
		if math.Abs(at-crossing) <= HandleHitPoints/2 {
			return false
		}
	}
	span := s.DragSpan()
	return at >= span.Start && at <= span.End
}

// interior keeps the crossings strictly inside the seam, sorted and de-duplicated:
// a divider that merely ends on the seam closes the seam but does not cut it.
func interior(start, end float64, crossings []float64) []float64 {
	var kept []float64
	for _, crossing := range crossings {
		if crossing > start && crossing < end && !slices.Contains(kept, crossing) {
			kept = append(kept, crossing)
		}
	}
	slices.Sort(kept)
	return kept
}

func spansBetween(start, end float64, crossings []float64) []Span {
	spans := make([]Span, 0, len(crossings)+1)
	from := start
	for _, crossing := range crossings {
		spans = append(spans, Span{Start: from, End: crossing})
		from = crossing
	}
	return append(spans, Span{Start: from, End: end})
}

// gripAt centers the capsule on the span and keeps it inside, so a span shorter
// than the capsule still gets a grabbable handle instead of an overflow.
func gripAt(span Span) Span {
	half := float64(HandlePoints) / 2
	mid := span.Mid()
	return Span{Start: max(span.Start, mid-half), End: min(span.End, mid+half)}
}
