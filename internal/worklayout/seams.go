package worklayout

// Seam is one divider between two leaves together with the perpendicular
// dividers that meet it. Two leaves give one open seam, a T junction gives a seam
// closed by one crossing and a cross junction gives a seam cut in two.
//
// Path names the split that produced this divider, so a handle can move the
// ratio it belongs to without searching the tree for the line it was drawn on.
type Seam struct {
	Line      Line
	Crossings []float64
	Path      Path
}

// Handle places the seam's handle, exactly as HandleSegment does for a bare line.
func (s Seam) Handle() Segment {
	return HandleSegment(s.Line, s.Crossings)
}

// Seams lists every divider of the laid-out tree in the order the tree declares
// them: a split's own divider before its children's. Crossings are the
// perpendicular dividers that meet the seam, including dividers that merely end
// on it.
func Seams(t Tree, area Rect) []Seam {
	lines := dividersOf(t, area, nil)
	seams := make([]Seam, len(lines))
	for i, line := range lines {
		_, ok, _, start, end := line.Line.orientation()
		if !ok {
			continue
		}
		seams[i].Line = line.Line
		seams[i].Path = line.Path
		for j, other := range lines {
			if i == j {
				continue
			}
			if crossing, ok := crossesAt(line.Line, other.Line); ok {
				seams[i].Crossings = append(seams[i].Crossings, crossing)
			}
		}
		seams[i].Crossings = interior(start, end, seams[i].Crossings)
	}
	return seams
}

// divider is one seam line with the path of the split that drew it.
type divider struct {
	Line Line
	Path Path
}

func dividersOf(t Tree, area Rect, path Path) []divider {
	split, ok := t.(*Split)
	if !ok {
		return nil
	}
	first, second := divide(area, split.Axis, normalizedRatio(split.Ratio))
	var line Line
	if split.Axis == AxisHorizontal {
		line = Line{From: Point{X: second.X, Y: area.Y}, To: Point{X: second.X, Y: area.Bottom()}}
	} else {
		line = Line{From: Point{X: area.X, Y: second.Y}, To: Point{X: area.Right(), Y: second.Y}}
	}
	lines := []divider{{Line: line, Path: append(Path(nil), path...)}}
	lines = append(lines, dividersOf(split.First, first, append(append(Path(nil), path...), 0))...)
	return append(lines, dividersOf(split.Second, second, append(append(Path(nil), path...), 1))...)
}

// crossesAt reports the coordinate along line where the perpendicular seam meets
// it. Same-orientation seams never cross here: collinear dividers stay separate
// seams, which is what the cross-junction handle placement needs.
func crossesAt(line, other Line) (float64, bool) {
	verticalA, okA, posA, startA, endA := line.orientation()
	verticalB, okB, posB, startB, endB := other.orientation()
	if !okA || !okB || verticalA == verticalB {
		return 0, false
	}
	// The other divider's constant coordinate must fall on line, and line's
	// constant coordinate must fall on the other divider.
	if posB < startA || posB > endA || posA < startB || posA > endB {
		return 0, false
	}
	return posB, true
}
