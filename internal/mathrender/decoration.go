package mathrender

import (
	"errors"
	"slices"
	"strings"

	"github.com/caelyreth/untie/display"
	"github.com/caelyreth/untie/geometry"
	"github.com/caelyreth/untie/identity"
	"github.com/caelyreth/untie/ir"
)

type decoration struct {
	node      ir.Node
	command   string
	thickness float32
	baseline  *tableBaseline
}

type decorations []decoration

// Negative kerns at a row's left edge reduce the advance but may put ink
// before the origin. Measure them at the other edge, then shift just the ink.
func (d *decorations) leadingSpaces(items []ir.Node) []ir.Node {
	first := 0
	for first < len(items) {
		space, ok := items[first].(*ir.Space)
		if !ok || space.Amount.Value >= 0 {
			break
		}
		first++
	}
	if first == 0 || first == len(items) {
		return items
	}
	span := items[first].NodeBase().Span
	body := ir.NewRow(span, items[first:]...)
	frame := ir.NewRow(span, body)
	frame.Items = append(frame.Items, items[:first]...)
	*d = append(*d, decoration{node: frame})
	return []ir.Node{frame}
}

func (d *decorations) reserve(b *ir.Box, command string) bool {
	var top, right, bottom, left int64
	switch command {
	case "widehat", "widecheck", "widetilde", "overlinesegment", "hat", "check", "tilde", "vec",
		"overgroup", "overparen", "overrightarrow", "overleftarrow", "overleftrightarrow", "overleftharpoon", "overrightharpoon":
		top = 350000
	case "utilde", "underlinesegment", "undergroup", "underparen", "underrightarrow", "underleftarrow", "underleftrightarrow":
		bottom = 350000
	case "angl", "angln":
		top, right = 170000, 180000
	case "phase":
		left, bottom = 580000, 150000
	case "mathreflectbox", "reflectbox":
		b.HasBorder = false
	default:
		return false
	}
	for i, value := range []int64{top, right, bottom, left} {
		b.Padding[i] = ir.RawLength(ir.LengthEm, value)
	}
	*d = append(*d, decoration{node: b, command: command})
	return true
}

// The inherited border carries the correct position and color. Replace its
// outline in the final frame, without mutating shared font path templates.
func (d decorations) apply(box *display.Box) error {
	if len(d) == 0 {
		return nil
	}
	areas := hitAreas(box)
	for _, m := range slices.Backward(d) {
		if m.baseline != nil {
			continue
		}
		switch node := m.node.(type) {
		case *ir.Glyph:
			directedIntegral(box, node, strings.HasSuffix(m.command, "ctrclockwise"))
			continue
		case *ir.Row:
			body := node.Items[0]
			shiftHorizontal(box, body, areas[node.NodeID].Width-areas[body.NodeBase().NodeID].Width)
			continue
		case *ir.Multiline:
			alignMultline(box, areas, node, m.command)
			continue
		case *ir.Fraction:
			adjustFraction(box, areas, node, m)
			continue
		case *ir.Table:
			if err := adjustTableRules(box, areas, node, m.command); err != nil {
				return err
			}
			continue
		}
		b := m.node.(*ir.Box)
		area, visible := areas[b.NodeID]
		if !visible {
			continue // inside a phantom
		}
		if !b.HasBorder {
			last := b.NodeID
			ir.Walk(b.Body, func(n ir.Node) bool {
				last = max(last, n.NodeBase().NodeID)
				return true
			})
			for i := range box.Items {
				it := &box.Items[i]
				if it.NodeID > b.NodeID && it.NodeID <= last {
					mirrorItem(box, it, area.X*2+area.Width)
				}
			}
			continue
		}
		for i := range box.Items {
			it := &box.Items[i]
			if it.NodeID != b.NodeID || it.Kind != display.ItemGlyphPath {
				continue
			}
			child := areas[b.Body.NodeBase().NodeID]
			space := area.Height - child.Height
			if space <= 0 || area.Width <= 0 {
				return errors.New("empty math decoration")
			}
			path := decorationPath(m.command, area.Width, area.Height, space)
			it.PathIndex = len(box.Paths)
			it.Em, it.At, it.Bound = 1, geometry.Point{X: area.X, Y: area.Y}, area
			box.Paths = append(box.Paths, display.PathTemplate{Bound: geometry.Rect{Width: area.Width, Height: area.Height}, Segments: path})
			break
		}
	}
	return nil
}

func alignMultline(box *display.Box, areas map[identity.NodeID]geometry.Rect, lines *ir.Multiline, src string) {
	if !strings.HasPrefix(src, `\begin{multline}`) {
		for _, cells := range lines.Rows {
			if len(cells) < 3 {
				continue
			}
			first := cells[0].NodeBase()
			at := first.Span.Start - lines.Span.Start
			if at >= 0 && at < len(src) && strings.HasPrefix(strings.TrimSpace(src[at:]), `\MoveEqLeft`) {
				// The alignment marker sits between the two content cells.
				shiftHorizontal(box, cells[2], -areas[first.NodeID].Width)
			}
		}
		return
	}
	frame := areas[lines.NodeID]
	body := strings.TrimPrefix(src, `\begin{multline}`)
	for i, cells := range lines.Rows {
		end := cellSeparator(body, 0)
		line := strings.TrimSpace(body[:end])
		body = body[min(end+2, len(body)):]
		if len(cells) != 1 {
			continue
		}
		right := i == len(lines.Rows)-1
		switch controlWord(line) {
		case "shoveleft":
			right = false
		case "shoveright":
			right = true
		default:
			if i > 0 && !right {
				continue
			}
		}
		row := cells[0]
		first := row.NodeBase().NodeID
		rect := areas[first]
		offset := frame.X - rect.X
		if right {
			offset += frame.Width - rect.Width
		}
		shiftHorizontal(box, row, offset)
	}
}

func shiftHorizontal(box *display.Box, node ir.Node, offset float32) {
	first := node.NodeBase().NodeID
	last := first
	ir.Walk(node, func(n ir.Node) bool {
		last = max(last, n.NodeBase().NodeID)
		return true
	})
	for k := range box.Items {
		it := &box.Items[k]
		if it.NodeID < first || it.NodeID > last {
			continue
		}
		it.Bound.X += offset
		if it.Kind == display.ItemRule {
			it.Rect.X += offset
		} else {
			it.At.X += offset
		}
	}
}

func mirrorItem(box *display.Box, it *display.Item, sum float32) {
	it.Bound.X = sum - it.Bound.X - it.Bound.Width
	if it.Kind == display.ItemRule {
		it.Rect.X = it.Bound.X
		return
	}
	path := box.Paths[it.PathIndex]
	path.Bound.X = -path.Bound.X - path.Bound.Width
	path.Segments = slices.Clone(path.Segments)
	for i := range path.Segments {
		for j := range path.Segments[i].Points {
			path.Segments[i].Points[j].X *= -1
		}
	}
	it.At.X = sum - it.At.X
	it.PathIndex = len(box.Paths)
	box.Paths = append(box.Paths, path)
}

func decorationPath(command string, w, h, space float32) geometry.Path {
	if shapes, ok := strings.CutPrefix(command, "enclose "); ok {
		return enclosurePath(shapes, w, h, space)
	}
	var path geometry.Path
	offset := float32(0)
	switch command {
	case "hat", "check", "tilde", "vec":
		width := min(w, space*1.5)
		offset, w = (w-width)/2, width
	}
	point := func(x, y float32) geometry.Point { return geometry.Point{X: x + offset, Y: y} }
	line := func(x, y float32) {
		op := geometry.SegLineTo
		if len(path) == 0 {
			op = geometry.SegMoveTo
		}
		path = append(path, geometry.Segment{Op: op, Points: [3]geometry.Point{point(x, y)}})
	}
	curve := func(a, b, c geometry.Point) {
		path = append(path, geometry.Segment{Op: geometry.SegCubeTo, Points: [3]geometry.Point{a, b, c}})
	}
	switch command {
	case "phase":
		t := space / 3
		line(0, h)
		line(2*space, 0)
		line(2*space+t, 0)
		line(t, h-t)
		line(w, h-t)
		line(w, h)
	case "angl", "angln":
		t := space / 3
		line(0, 0)
		line(w, 0)
		line(w, h)
		line(w-t, h)
		line(w-t, t)
		line(0, t)
	case "widehat", "widecheck", "hat", "check":
		y0, y1 := space*.48, float32(0)
		if command == "widecheck" || command == "check" {
			y0, y1 = y1, y0
		}
		t := space * .18
		line(0, y0)
		line(w/2, y1)
		line(w, y0)
		line(w, y0+t)
		line(w/2, y1+t)
		line(0, y0+t)
	case "widetilde", "utilde", "tilde":
		y := space * .33
		if command == "utilde" {
			y = h - space*.5
		}
		a, t := space*.32, space*.16
		line(0, y+a/2)
		curve(point(w*.28, y-a), point(w*.72, y+a), point(w, y-a/2))
		line(w, y-a/2+t)
		curve(point(w*.72, y+a+t), point(w*.28, y-a+t), point(0, y+a/2+t))
	case "overgroup", "undergroup", "overparen", "underparen":
		y, dir := float32(0), float32(1)
		if strings.HasPrefix(command, "under") {
			y, dir = h, -1
		}
		rise, t := dir*space*.65, dir*space*.15
		line(0, y+rise)
		curve(point(w*.22, y), point(w*.78, y), point(w, y+rise))
		curve(point(w*.74, y+t), point(w*.26, y+t), point(0, y+rise))
	case "overlinesegment", "underlinesegment":
		y, dir := float32(0), float32(1)
		if command == "underlinesegment" {
			y, dir = h, -1
		}
		t := min(space*.16, w/3)
		line(0, y)
		line(w, y)
		line(w, y+dir*3*t)
		line(w-t, y+dir*3*t)
		line(w-t, y+dir*t)
		line(t, y+dir*t)
		line(t, y+dir*3*t)
		line(0, y+dir*3*t)
	default:
		y := space * .35
		if strings.HasPrefix(command, "under") {
			y = h - y
		}
		left := strings.Contains(command, "left")
		right := strings.Contains(command, "right") || command == "vec"
		hook := strings.HasSuffix(command, "harpoon")
		t, head, rise := space*.085, min(w*.32, space*.43), space*.33
		line(0, y-t)
		if left {
			line(head, y-rise)
			line(head*.55, y-t)
		}
		if right {
			line(w-head*.55, y-t)
			line(w-head, y-rise)
		}
		line(w, y-t)
		line(w, y+t)
		if right && !hook {
			line(w-head, y+rise)
			line(w-head*.55, y+t)
		}
		if left && !hook {
			line(head*.55, y+t)
			line(head, y+rise)
		}
		line(0, y+t)
	}
	return append(path, geometry.Segment{Op: geometry.SegClose})
}
