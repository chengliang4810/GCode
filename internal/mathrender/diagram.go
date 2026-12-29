package mathrender

import (
	"errors"
	"strings"
)

// amscd alternates rows of objects and rows of vertical arrows. Expand only
// its grid syntax. All cells and arrow labels stay ordinary TeX.
func commutativeDiagrams(source string) (string, error) {
	var out strings.Builder
	for {
		before, rest, found := strings.Cut(source, `\begin{CD}`)
		out.WriteString(before)
		if !found {
			return out.String(), nil
		}
		body, tail, closed := strings.Cut(rest, `\end{CD}`)
		if !closed {
			return "", errors.New("unclosed CD environment")
		}
		out.WriteString(`\begin{matrix}`)
		vertical, first := false, true
		for body != "" {
			i := cellSeparator(body, '@')
			out.WriteString(body[:i])
			if i == len(body) {
				break
			}
			body = body[i:]
			if strings.HasPrefix(body, `\\`) {
				out.WriteString(`\\`)
				body = body[2:]
				vertical, first = !vertical, true
				continue
			}
			if len(body) < 2 {
				return "", errors.New("incomplete CD arrow")
			}
			kind := body[1]
			body = body[2:]
			if kind == '@' {
				out.WriteByte('@')
				continue
			}
			if vertical {
				if !first {
					out.WriteString("&&")
				}
			} else {
				out.WriteString("&")
			}
			first = false
			switch kind {
			case '=':
				out.WriteString(`\xlongequal{}`)
			case '|':
				out.WriteString(`\Vert`)
			case '.':
			case '<', '>', 'A', 'V':
				var labels [2]string
				for k := range labels {
					end := cellSeparator(body, kind)
					if end == len(body) || body[end] != kind {
						return "", errors.New("incomplete CD label")
					}
					labels[k], body = body[:end], body[end+1:]
				}
				switch kind {
				case '<', '>':
					arrow := `\xrightarrow`
					if kind == '<' {
						arrow = `\xleftarrow`
					}
					out.WriteString(arrow + `[{` + labels[1] + `}]{` + labels[0] + `}`)
				case 'A', 'V':
					arrow := `{\Large\downarrow}`
					if kind == 'A' {
						arrow = `{\Large\uparrow}`
					}
					out.WriteString(`\mathllap{\scriptstyle ` + labels[0] + `}` + arrow + `\mathrlap{\scriptstyle ` + labels[1] + `}`)
				}
			default:
				return "", errors.New("invalid CD arrow")
			}
			if !vertical {
				out.WriteString("&")
			}
		}
		out.WriteString(`\end{matrix}`)
		source = tail
	}
}

func cellSeparator(s string, separator byte) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		if depth == 0 && (s[i] == separator || strings.HasPrefix(s[i:], `\\`)) {
			return i
		}
		switch s[i] {
		case '\\':
			i += max(1, len(controlWord(s[i:])))
		case '{':
			depth++
		case '}':
			depth--
		}
	}
	return len(s)
}
