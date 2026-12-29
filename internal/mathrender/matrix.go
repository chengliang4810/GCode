package mathrender

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

var matrixGenerator = regexp.MustCompile(`\\(imat|identitymatrix|zmat|zeromatrix|xmat|xmatrix|pmat|paulimatrix|a?dmat|(?:anti)?diagonalmatrix)\b`)

// Physics matrix commands supply cells to the enclosing matrix. Never
// process generated cells as another generation request.
func generatedMatrices(src string) (string, error) {
	var out strings.Builder
	for {
		match := matrixGenerator.FindStringSubmatchIndex(src)
		if match == nil {
			if out.Len() == 0 {
				return src, nil
			}
			return out.String() + src, nil
		}
		out.WriteString(src[:match[0]])
		command := src[match[2]:match[3]]
		cells, rest, ok := matrixCells(command, strings.TrimLeft(src[match[1]:], " \t\r\n"))
		if !ok || out.Len()+len(cells)+len(rest) > limits.MaxSourceBytes {
			return "", errors.New("invalid matrix generator or excessive dimensions")
		}
		if out.Len() == 0 && strings.TrimSpace(rest) == "" {
			return matrixBody("", cells, false), nil
		}
		out.WriteString(cells)
		src = rest
	}
}

func matrixCells(command, rest string) (string, string, bool) {
	indexed := false
	if command == "xmat" || command == "xmatrix" {
		rest, indexed = strings.CutPrefix(rest, "*")
	}
	arg := func() string {
		rest = strings.TrimLeft(rest, " \t\r\n")
		if !strings.HasPrefix(rest, "{") {
			return ""
		}
		value, tail, ok := group(rest)
		if !ok {
			return ""
		}
		rest = tail
		return strings.TrimSpace(value)
	}
	number := func() int { n, _ := strconv.Atoi(arg()); return n }
	var rows, cols int
	var fill string
	var diagonal []string
	anti := false
	switch command {
	case "pmat", "paulimatrix":
		switch arg() {
		case "0":
			return `1&0\\0&1`, rest, true
		case "1", "x":
			return `0&1\\1&0`, rest, true
		case "2", "y":
			return `0&-i\\i&0`, rest, true
		case "3", "z":
			return `1&0\\0&-1`, rest, true
		default:
			return "", "", false
		}
	case "imat", "identitymatrix":
		rows = number()
		cols = rows
		fill = "0"
	case "zmat", "zeromatrix", "xmat", "xmatrix":
		fill = "0"
		if command[0] == 'x' {
			fill = arg()
			if fill == "" {
				return "", "", false
			}
		}
		rows, cols = number(), number()
	case "dmat", "admat", "diagonalmatrix", "antidiagonalmatrix":
		anti = command[0] == 'a'
		elements := arg()
		for elements != "" {
			i := cellSeparator(elements, ',')
			value := strings.TrimSpace(elements[:i])
			if value == "" {
				return "", "", false
			}
			diagonal = append(diagonal, value)
			if i == len(elements) {
				break
			}
			if elements[i] != ',' || i+1 == len(elements) {
				return "", "", false
			}
			elements = elements[i+1:]
		}
		rows, cols = len(diagonal), len(diagonal)
	}
	if rows < 1 || cols < 1 || rows > limits.MaxTableCells/cols || len(fill)*rows*cols > limits.MaxSourceBytes {
		return "", "", false
	}
	var cells strings.Builder
	for i := 1; i <= rows; i++ {
		if i > 1 {
			cells.WriteString(`\\`)
		}
		for j := 1; j <= cols; j++ {
			if j > 1 {
				cells.WriteByte('&')
			}
			switch {
			case (command == "imat" || command == "identitymatrix") && i == j:
				cells.WriteByte('1')
			case diagonal != nil && ((!anti && i == j) || (anti && i+j == cols+1)):
				cells.WriteString(diagonal[i-1])
			default:
				cells.WriteString(fill)
				if indexed && rows*cols > 1 {
					cells.WriteString("_{")
					if rows > 1 {
						cells.WriteString("{" + strconv.Itoa(i) + "}")
					}
					if cols > 1 {
						cells.WriteString("{" + strconv.Itoa(j) + "}")
					}
					cells.WriteByte('}')
				}
			}
		}
		if cells.Len() > limits.MaxSourceBytes {
			return "", "", false
		}
	}
	return cells.String(), rest, true
}
