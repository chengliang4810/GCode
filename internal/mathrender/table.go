package mathrender

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/caelyreth/untie/display"
	"github.com/caelyreth/untie/geometry"
	"github.com/caelyreth/untie/identity"
	"github.com/caelyreth/untie/ir"
)

var (
	parserOption  = regexp.MustCompile(`\\(?:displaylimits(?:\b|_)|cfrac\s*\[[lr]\]|cline\s*\{\s*\d+\s*-\s*\d+\s*\})`)
	tableRule     = regexp.MustCompile(`\\(?:hline\b|cline\s*\{\s*(\d+)\s*-\s*(\d+)\s*\})`)
	tablePosition = regexp.MustCompile(`\\(begin|end)\{(?:array|alignedat|aligned|gathered|multlined)\}`)
	dotsAcross    = regexp.MustCompile(`\\hdotsfor(?:\[[\d.]+\])?\{(\d+)\}`)
)

// Keep byte offsets stable so positions in the parsed tree still identify
// the options requested in the source.
func parserSource(s string) string {
	hasFences := sizedDoubleFence.MatchString(s)
	hasBoxes := boxOptions.MatchString(s)
	if !hasFences && !hasBoxes && !strings.Contains(s, `{multline}`) && !strings.Contains(s, `\cline`) && !strings.Contains(s, `\cfrac`) && !strings.Contains(s, `\displaylimits`) {
		return s
	}
	s, literals := protectLiterals(s)
	if hasFences {
		s = sizedDoubleFence.ReplaceAllStringFunc(s, parseDoubleFence)
	}
	if hasBoxes {
		s = boxOptions.ReplaceAllStringFunc(s, parseBoxOptions)
	}
	s = strings.ReplaceAll(s, `\begin{multline}`, `\begin{gathered}`)
	s = strings.ReplaceAll(s, `\end{multline}`, `\end{gathered}`)
	s = parserOption.ReplaceAllStringFunc(s, func(part string) string {
		base := `\cfrac`
		if strings.HasPrefix(part, `\cline`) {
			base = `\hline`
		} else if strings.HasPrefix(part, `\displaylimits`) {
			return `\limits` + strings.Repeat(" ", len("display")) + strings.TrimPrefix(part, `\displaylimits`)
		}
		return base + strings.Repeat(" ", len(part)-len(base))
	})
	if len(literals) != 0 {
		s = strings.NewReplacer(literals...).Replace(s)
	}
	return s
}

func adjustTableRules(box *display.Box, areas map[identity.NodeID]geometry.Rect, table *ir.Table, src string) error {
	if strings.Contains(src, `\multicolumn`) {
		if err := alignSpanningCells(box, areas, table, src); err != nil {
			return err
		}
	}
	rules := tableRule.FindAllStringSubmatch(src, -1)
	for i := range box.Items {
		it := &box.Items[i]
		if it.NodeID != table.NodeID || it.Kind != display.ItemRule || it.Rect.Width <= it.Rect.Height || len(rules) == 0 {
			continue
		}
		m := rules[0]
		rules = rules[1:]
		if m[1] == "" {
			continue
		}
		first, _ := strconv.Atoi(m[1])
		last, _ := strconv.Atoi(m[2])
		cols := len(table.Columns)
		for _, row := range table.Rows {
			cols = max(cols, len(row.Cells))
		}
		if first < 1 || first > last || last > cols {
			return errors.New("invalid column range")
		}
		edge := func(col int) float32 {
			left, right := it.Rect.X, it.Rect.X+it.Rect.Width
			if col == 0 {
				return left
			}
			if col == cols {
				return right
			}
			for _, row := range table.Rows {
				for k, cell := range row.Cells {
					if r, ok := areas[cell.NodeBase().NodeID]; ok {
						if k < col {
							left = max(left, r.X+r.Width)
						} else {
							right = min(right, r.X)
						}
					}
				}
			}
			return (left + right) / 2
		}
		x, end := edge(first-1), edge(last)
		it.Rect.X, it.Rect.Width = x, end-x
		it.Bound = it.Rect
	}
	return nil
}

func alignSpanningCells(box *display.Box, areas map[identity.NodeID]geometry.Rect, table *ir.Table, src string) error {
	cols := len(table.Columns)
	if spec, ok := strings.CutPrefix(src, `\begin{array}`); ok {
		// Untie extends the column list when it encounters extra cells.
		// A span must still fit the columns declared in the array preamble.
		preamble, _, _ := group(spec)
		cols = strings.Count(preamble, "l") + strings.Count(preamble, "c") + strings.Count(preamble, "r")
	}
	for _, row := range table.Rows {
		for col, cell := range row.Cells {
			base := cell.NodeBase()
			start := base.Span.Start - table.Span.Start
			if start < 0 || start >= len(src) {
				continue
			}
			spec := columnSpan.FindStringSubmatch(strings.TrimLeft(src[start:], " \t\n\r"))
			if spec == nil {
				continue
			}
			n, _ := strconv.Atoi(spec[1])
			if n < 1 || col+n > len(row.Cells) || (cols > 0 && col+n > cols) {
				return errors.New("column span exceeds table width")
			}
			rect := areas[base.NodeID]
			left, right := rect.X, rect.X+rect.Width
			for _, other := range table.Rows {
				for j := col; j < min(col+n, len(other.Cells)); j++ {
					if r, ok := areas[other.Cells[j].NodeBase().NodeID]; ok {
						left, right = min(left, r.X), max(right, r.X+r.Width)
					}
				}
			}
			target := left
			switch spec[2] {
			case "c":
				target = (right + left - rect.Width) / 2
			case "r":
				target = right - rect.Width
			}
			shiftHorizontal(box, cell, target-rect.X)
		}
	}
	return nil
}

func positionedTables(src string) string {
	var out strings.Builder
	var wrapped []bool
	pos := 0
	for _, m := range tablePosition.FindAllStringSubmatchIndex(src, -1) {
		out.WriteString(src[pos:m[0]])
		token := src[m[0]:m[1]]
		pos = m[1]
		if src[m[2]:m[3]] == "begin" {
			tail := strings.TrimLeft(src[pos:], " \n\t\r")
			move := false
			if len(tail) >= 3 && tail[0] == '[' && tail[2] == ']' && strings.ContainsRune("tbc", rune(tail[1])) {
				pos = len(src) - len(tail) + 3
				switch tail[1] {
				case 't':
					out.WriteString(`\vtop{`)
					move = true
				case 'b':
					out.WriteString(`\vbox{`)
					move = true
				}
			}
			wrapped = append(wrapped, move)
			out.WriteString(token)
		} else {
			out.WriteString(token)
			if last := len(wrapped) - 1; last >= 0 {
				if wrapped[last] {
					out.WriteByte('}')
				}
				wrapped = wrapped[:last]
			}
		}
	}
	if pos == 0 {
		return src
	}
	out.WriteString(src[pos:])
	return out.String()
}

func tableNotation(src string) (string, error) {
	var err error
	if strings.Contains(src, `\begin{empheq}`) {
		src, err = emphasizedEquations(src)
		if err != nil {
			return "", err
		}
	}
	if strings.Contains(src, "[t]") || strings.Contains(src, "[b]") || strings.Contains(src, "[c]") {
		src = positionedTables(src)
	}
	if strings.Contains(src, `\begin{multlined}`) {
		src, err = sizedMultlined(src)
		if err != nil {
			return "", err
		}
	}
	if strings.Contains(src, `\hdotsfor`) {
		size := len(src)
		src = dotsAcross.ReplaceAllStringFunc(src, func(match string) string {
			n, _ := strconv.Atoi(dotsAcross.FindStringSubmatch(match)[1])
			if n < 1 || n > limits.MaxTableCells || size+7*n > limits.MaxSourceBytes {
				return match
			}
			size += 7*n - len(match)
			return strings.Repeat(`\cdots&`, n-1) + `\cdots`
		})
	}
	if !strings.Contains(src, `\begin{array}`) {
		return src, nil
	}
	var out strings.Builder
	for {
		before, tail, ok := strings.Cut(src, `\begin{array}`)
		if !ok {
			return out.String() + src, nil
		}
		out.WriteString(before + `\begin{array}`)
		tail = strings.TrimLeft(tail, " \t\r\n")
		spec, rest, ok := group(tail)
		if !ok || tail[0] != '{' {
			return "", errors.New("missing array columns")
		}
		var columns strings.Builder
		insertions := make(map[int]string)
		count := 0
		for len(spec) > 0 {
			sym := spec[0]
			spec = spec[1:]
			switch sym {
			case '*':
				repeat, tail, ok := group(spec)
				n, _ := strconv.Atoi(repeat)
				pattern, tail, valid := group(tail)
				if !ok || !valid || n < 1 || strings.Contains(pattern, "*") || n > limits.MaxTableCells || len(pattern)*n+len(tail) > limits.MaxSourceBytes {
					return "", errors.New("invalid array repetition")
				}
				spec = strings.Repeat(pattern, n) + tail
			case '@':
				material, tail, ok := group(spec)
				if !ok {
					return "", errors.New("invalid intercolumn material")
				}
				if material != "" {
					insertions[count] = material
				}
				spec = tail
			default:
				if sym == 'c' || sym == 'l' || sym == 'r' {
					count++
				}
				columns.WriteByte(sym)
			}
		}
		out.WriteString("{" + columns.String() + "}")
		src = rest
		if len(insertions) > 0 {
			body, tail, ok := strings.Cut(rest, `\end{array}`)
			if !ok {
				return "", errors.New("unclosed array")
			}
			col := 0
			for body != "" {
				n := cellSeparator(body, '&')
				if col == 0 {
					out.WriteString(insertions[0])
				}
				out.WriteString(body[:n])
				col++
				out.WriteString(insertions[col])
				if out.Len() > limits.MaxSourceBytes {
					return "", errors.New("array exceeds layout limits")
				}
				if n == len(body) {
					break
				}
				if body[n] == '&' {
					out.WriteString("&")
					body = body[n+1:]
				} else {
					out.WriteString(`\\`)
					body = body[n+2:]
					col = 0
				}
			}
			out.WriteString(`\end{array}`)
			src = tail
		}
	}
}

type tableBaseline struct {
	outer, inner *ir.Row
	shift        *ir.Raise
}

// A zero-size row records the actual baseline in the hit map, even if the
// cell contains only a fraction. Measure once before laying out its parent.
func (d *decorations) alignTable(b *ir.Box, bottom bool) {
	b.HasBorder, b.Padding = false, [4]ir.Length{}
	var cells []ir.Node
	ir.Walk(b.Body, func(n ir.Node) bool {
		if len(cells) > 0 {
			return false
		}
		index := func(count int) int {
			if bottom {
				return count - 1
			}
			return 0
		}
		switch grid := n.(type) {
		case *ir.Table:
			if len(grid.Rows) > 1 {
				cells = grid.Rows[index(len(grid.Rows))].Cells
			}
		case *ir.Multiline:
			if len(grid.Rows) > 0 {
				cells = grid.Rows[index(len(grid.Rows))]
			}
		}
		return true
	})
	for _, cell := range cells {
		row, ok := cell.(*ir.Row)
		if !ok {
			continue
		}
		marker := func() *ir.Row { return ir.NewRow(b.Span, ir.NewSpace(b.Span, ir.SpaceExplicit, ir.Length{})) }
		m := &tableBaseline{outer: marker(), inner: marker(), shift: ir.NewRaise(b.Span, b.Body, ir.Length{})}
		row.Items = append(row.Items, m.inner)
		b.Body = ir.NewRow(b.Span, m.outer, m.shift)
		*d = append(*d, decoration{node: b, baseline: m})
		return
	}
}

func (d decorations) measureBaselines(box *display.Box) (bool, error) {
	var areas map[identity.NodeID]geometry.Rect
	changed := false
	for _, mark := range d {
		m := mark.baseline
		if m == nil {
			continue
		}
		if areas == nil {
			areas = hitAreas(box)
		}
		outer, ok := areas[m.outer.NodeID]
		inner, found := areas[m.inner.NodeID]
		if !ok || !found || inner.Y == outer.Y {
			continue
		}
		amount, err := ir.DipLength(float64(inner.Y - outer.Y))
		if err != nil {
			return false, err
		}
		m.shift.Amount = amount
		changed = true
	}
	return changed, nil
}
