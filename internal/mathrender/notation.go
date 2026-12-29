package mathrender

import (
	"errors"
	"regexp"
	"strings"
)

var (
	primePower    = regexp.MustCompile(`('+)\s*\^\s*(\{|\\(?:[a-zA-Z]+|.)|[^\s\\{}^_])`)
	primitives    = regexp.MustCompile(`\\(?:root|buildrel|(?:over|above|atop)withdelims|ref(?:eq)?|raise|lower|move(?:left|right)|Rule|Space|xmathstrut|ArrowBetweenLines|MoveEqLeft)(?:[^a-zA-Z]|$)`)
	plainRoot     = regexp.MustCompile(`\\root\s+([^][&\n]+?)\\of\b\s*`)
	buildRelation = regexp.MustCompile(`\\buildrel\s*(.+?)\\over\b\s*`)
	plainRef      = regexp.MustCompile(`\\ref(?:eq)?\s*\{([^{}\\]+)\}`)
	plainMove     = regexp.MustCompile(`\\(raise|lower|moveleft|moveright)\s*\{?([+-]?[\d.]+(?:em|ex|mu|pt|px|in|mm|cm|bp))\}?\s*(\\hbox\s*)?\{`)
	ruleDepth     = regexp.MustCompile(`\\(Rule|Space)\s*\{([^{}]+)\}\s*\{([^{}]+)\}\s*\{([^{}]+)\}`)
	lineArrow     = regexp.MustCompile(`\\ArrowBetweenLines(\*)?(?:\[([^][]*)\])?`)
	moveEquation  = regexp.MustCompile(`\\MoveEqLeft(?:\[([\d.]+)\])?`)
	mathStrut     = regexp.MustCompile(`\\xmathstrut(?:\[([\d.]+)\])?\{([\d.]+)\}`)
)

func combinePrimePower(src string) string {
	parts := primePower.FindStringSubmatch(src)
	prefix := "^{" + strings.Repeat(`\prime `, len(parts[1]))
	if parts[2] == "{" {
		return prefix
	}
	return prefix + parts[2] + "}"
}

func plainNotation(src string) (string, error) {
	if strings.Contains(src, `withdelims`) {
		var err error
		src, err = delimiterFractions(src)
		if err != nil {
			return "", err
		}
	}
	src = plainRoot.ReplaceAllString(src, `\sqrt[{$1}]`)
	src = buildRelation.ReplaceAllString(src, `\overset{$1}`)
	if strings.Contains(src, `\ref`) {
		refs := equationReferences(src)
		src = plainRef.ReplaceAllStringFunc(src, func(token string) string {
			return `\text{` + refs[plainRef.FindStringSubmatch(token)[1]] + "}"
		})
	}
	src = ruleDepth.ReplaceAllStringFunc(src, func(token string) string {
		m := ruleDepth.FindStringSubmatch(token)
		above := normalizeDimension(`\rule{` + m[2] + "}{" + m[3] + "}")
		below := normalizeDimension(`\rule[` + negateLength(m[4]) + "]{" + m[2] + "}{" + m[4] + "}")
		body := `\mathrlap{` + above + "}" + below
		if m[1] == "Space" {
			return `\phantom{` + body + "}"
		}
		return body
	})
	src = lineArrow.ReplaceAllStringFunc(src, func(token string) string {
		m := lineArrow.FindStringSubmatch(token)
		arrow := m[2]
		if arrow == "" {
			arrow = `\Longleftrightarrow`
		}
		if m[1] != "" {
			arrow = "&" + arrow
		}
		return arrow + `\\`
	})
	src = moveEquation.ReplaceAllStringFunc(src, func(token string) string {
		value := moveEquation.FindStringSubmatch(token)[1]
		if value == "" {
			value = "2"
		}
		return `\MoveEqLeft{` + value + `em}&`
	})
	src = mathStrut.ReplaceAllStringFunc(src, func(token string) string {
		m := mathStrut.FindStringSubmatch(token)
		depth := m[1]
		if depth == "" {
			depth = m[2]
		}
		return `\vphantom{\raisebox{` + m[2] + `em}{(}\raisebox{-` + depth + `em}{)}}`
	})
	var out strings.Builder
	for {
		m := plainMove.FindStringSubmatchIndex(src)
		if m == nil {
			return out.String() + src, nil
		}
		body, tail, ok := group(src[m[1]-1:])
		if !ok {
			return "", errors.New("missing shifted content")
		}
		out.WriteString(src[:m[0]])
		cmd, distance := src[m[2]:m[3]], src[m[4]:m[5]]
		if cmd == "lower" || cmd == "moveleft" {
			distance = negateLength(distance)
		}
		if cmd == "lower" || cmd == "raise" {
			if m[6] < 0 {
				body = `\(` + body + `\)`
			}
			out.WriteString(normalizeDimension(`\raisebox{`+distance+"}") + "{" + body + "}")
		} else {
			if m[6] >= 0 {
				body = `\text{` + body + "}"
			}
			out.WriteString(normalizeDimension(`\hspace{`+distance+"}") + "{" + body + "}" + normalizeDimension(`\hspace{`+negateLength(distance)+"}"))
		}
		src = tail
	}
}

func negateLength(dim string) string {
	if val, ok := strings.CutPrefix(dim, "-"); ok {
		return val
	}
	return "-" + strings.TrimPrefix(dim, "+")
}

func numberedAlign(body string, left bool) string {
	var out strings.Builder
	if left {
		out.WriteString("{lrl}")
	} else {
		out.WriteString("{rlr}")
	}
	for body != "" {
		i := cellSeparator(body, 0)
		row := body[:i]
		if left {
			first := cellSeparator(row, '&')
			if first < len(row) {
				second := first + 1 + cellSeparator(row[first+1:], '&')
				if second < len(row) {
					row = row[second+1:] + "&" + row[:second]
				}
			}
		}
		out.WriteString(row)
		if i == len(body) {
			break
		}
		out.WriteString(`\\`)
		body = body[i+2:]
	}
	return out.String()
}

var infixDelims = regexp.MustCompile(`\\(above|over|atop)withdelims\s*(\\[a-zA-Z]+|\\.|[^{}\s])\s*(\\[a-zA-Z]+|\\.|[^{}\s])\s*`)
var infixWidth = regexp.MustCompile(`^[+]?(?:\d+(?:\.\d*)?|\.\d+)(?:em|ex|pt|mu|px|cm|mm|in)`)

// TeX infix fractions take their numerator and denominator from the
// containing group, including any nested groups on either side.
func delimiterFractions(src string) (string, error) {
	for {
		m := infixDelims.FindStringSubmatchIndex(src)
		if m == nil {
			return src, nil
		}
		var stack []int
		for i := 0; i < m[0]; i++ {
			switch src[i] {
			case '\\':
				i += max(1, len(controlWord(src[i:])))
			case '{':
				stack = append(stack, i)
			case '}':
				if len(stack) == 0 {
					return "", errors.New("unexpected end of fraction")
				}
				stack = stack[:len(stack)-1]
			}
		}
		start, end := 0, len(src)
		if len(stack) > 0 {
			start = stack[len(stack)-1]
			_, tail, ok := group(src[start:])
			if !ok {
				return "", errors.New("unclosed delimited fraction")
			}
			start++
			end = len(src) - len(tail) - 1
		}
		if m[1] > end {
			return "", errors.New("invalid fraction delimiters")
		}
		top, bottom := src[start:m[0]], src[m[1]:end]
		thickness := ""
		switch src[m[2]:m[3]] {
		case "atop":
			thickness = "0pt"
		case "above":
			thickness = infixWidth.FindString(bottom)
			if thickness == "" {
				return "", errors.New("missing fraction thickness")
			}
			bottom = bottom[len(thickness):]
			thickness = normalizeDimension(thickness)
		}
		frac := `\genfrac{` + src[m[4]:m[5]] + "}{" + src[m[6]:m[7]] + "}{" + thickness + "}{}{" + top + "}{" + bottom + "}"
		src = src[:start] + frac + src[end:]
		if len(src) > limits.MaxSourceBytes {
			return "", errors.New("fraction too large")
		}
	}
}
