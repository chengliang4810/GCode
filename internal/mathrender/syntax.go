package mathrender

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Take one balanced argument, keeping escaped delimiters, row separators,
// and nested groups inside it. The caller consumes any leading whitespace.
func group(s string) (body, tail string, ok bool) {
	if len(s) < 2 {
		return "", s, false
	}
	open := s[0]
	var close byte
	switch open {
	case '{':
		close = '}'
	case '(':
		close = ')'
	case '[':
		close = ']'
	case '|':
		close = '|'
	default:
		return "", s, false
	}
	depth, braces := 1, 0
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '\\' {
			i += max(1, len(controlWord(s[i:])))
			continue
		}
		if open != '{' {
			if c == '{' {
				braces++
				continue
			}
			if c == '}' {
				braces--
				continue
			}
			if braces != 0 {
				continue
			}
		}
		if c == close {
			depth--
			if depth == 0 {
				return s[1:i], s[i+1:], true
			}
		} else if c == open {
			depth++
		}
	}
	return "", s, false
}

// Keep literal text and TeX comments intact while expanding math notation.
// No user input can contain the NUL used in the temporary indices.
func protectLiterals(src string) (string, []string) {
	if !strings.Contains(src, `\verb`) && !strings.Contains(src, "%") && !strings.Contains(src, `\url`) && !strings.Contains(src, `\href`) && !strings.Contains(src, "'") {
		return src, nil
	}
	var out strings.Builder
	var pairs []string
	first := 0
	for i := 0; i < len(src); {
		start := i
		switch src[i] {
		case '%':
			if end := strings.IndexByte(src[i:], '\n'); end >= 0 {
				i += end
			} else {
				i = len(src)
			}
		case '\\':
			name := controlWord(src[i:])
			i = min(len(src), i+1+max(1, len(name)))
			switch name {
			case "verb":
				if i < len(src) && src[i] == '*' {
					i++
				}
				if i == len(src) {
					continue
				}
				_, width := utf8.DecodeRuneInString(src[i:])
				end := strings.Index(src[i+width:], src[i:i+width])
				if end < 0 {
					continue
				}
				i += width*2 + end
			case "url", "href", "text", "textrm", "textit", "textbf", "textsf", "texttt", "textnormal", "mbox", "hbox":
				if i == len(src) || src[i] != '{' {
					continue
				}
				body, tail, ok := group(src[i:])
				if !ok {
					continue
				}
				if name != "url" && name != "href" && (!strings.Contains(body, "'") || strings.ContainsAny(body, `$\`)) {
					continue
				}
				i = len(src) - len(tail)
			default:
				continue
			}
		default:
			i++
			continue
		}
		key := "\x00" + strconv.Itoa(len(pairs)/2) + "\x00"
		out.WriteString(src[first:start])
		out.WriteString(key)
		pairs = append(pairs, key, src[start:i])
		first = i
	}
	if len(pairs) == 0 {
		return src, nil
	}
	out.WriteString(src[first:])
	return out.String(), pairs
}

var (
	dimensionCommand = regexp.MustCompile(`\\(?:rule\s*(?:\[[^][]*\]\s*)?\{[^{}]*\}\s*\{[^{}]*\}|(?:[hv]space|m?kern|[hm]skip|raisebox|above)\s*\{?[+-]?[\d.]+\s*[a-z]+|\\\s*\[[^][]*\])`)
	absoluteUnit     = regexp.MustCompile(`([+-]?(?:\d+(?:\.\d*)?|\.\d+))\s*(cm|mm|in|px|bp|pc|sp|dd|cc)\b`)
)

func normalizeDimension(cmd string) string {
	if size, ok := strings.CutPrefix(cmd, `\mskip`); ok && !strings.Contains(size, "{") {
		cmd = `\mskip{` + strings.TrimSpace(size) + "}"
	}
	return absoluteUnit.ReplaceAllStringFunc(cmd, func(dim string) string {
		m := absoluteUnit.FindStringSubmatch(dim)
		v, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return dim
		}
		switch m[2] {
		case "cm":
			v *= 72 / 2.54
		case "mm":
			v *= 72 / 25.4
		case "in":
			v *= 72
		case "px":
			v *= .75
		case "pc":
			v *= 12
		case "sp":
			v /= 65536
		case "dd":
			v *= 1238.0 / 1157
		case "cc":
			v *= 12 * 1238.0 / 1157
		}
		return strconv.FormatFloat(v, 'f', 6, 64) + "pt"
	})
}

// A bare TeX line break in chat is a sequence of equations. An enclosing
// group or environment owns its own breaks (matrices, substack, cases).
func standaloneRows(src string) string {
	depth := 0
	multiple, aligned := false, false
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '{':
			depth++
		case '}':
			depth--
		case '&':
			aligned = aligned || depth == 0
		case '\\':
			name := controlWord(src[i:])
			switch name {
			case "begin":
				depth++
			case "end":
				depth--
			case "":
				if depth == 0 && strings.HasPrefix(src[i:], `\\`) {
					multiple = true
				}
			}
			i += max(1, len(name))
		}
	}
	if !multiple || depth != 0 {
		return src
	}
	if aligned {
		return `\begin{align*}` + src + `\end{align*}`
	}
	return `\begin{gather*}` + src + `\end{gather*}`
}
