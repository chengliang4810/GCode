package worklayout

// Seam is one divider between two leaves together with the perpendicular
// dividers that meet it. Two leaves give one open seam, a T junction gives a seam
// closed by one crossing and a cross junction gives a seam cut in two.
type Seam struct {
	Line      Line
	Crossings []float64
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
	lines := dividersOf(t, area)
	seams := make([]Seam, len(lines))
	for i, line := range lines {
		_, ok, _, start, end := line.orientation()
		if !ok {
			continue
		}
		seams[i].Line = line
		for j, other := range lines {
			if i == j {
				continue
			}
			if crossing, ok := crossesAt(line, other); ok {
				seams[i].Crossings = append(seams[i].Crossings, crossing)
			}
		}
		seams[i].Crossings = interior(start, end, seams[i].Crossings)
	}
	return seams
}

func dividersOf(t Tree, area Rect) []Line {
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
	lines := []Line{line}
	lines = append(lines, dividersOf(split.First, first)...)
	return append(lines, dividersOf(split.Second, second)...)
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
