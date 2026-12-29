package mathrender

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/caelyreth/untie"
)

func addMathTools(commands map[string]untie.Macro) {
	commands["multicolumn"] = untie.Macro{Body: `{#3}`, Args: 3}
	commands["MoveEqLeft"] = untie.Macro{Body: `\hspace{#1}`, Args: 1}
	for name, body := range map[string]string{
		"colondash": ":-", "dashcolon": "-:", "Colondash": "::-", "Dashcolon": "-::",
		"Simcolon": `\sim\!::`, "Approxcolon": `\approx\!::`,
		"vcentercolon": ":", "ordinarycolon": ":", "MTThinColon": `\,:\,`,
		"nuparrow": `\not\uparrow`, "ndownarrow": `\not\downarrow`,
	} {
		commands[name] = untie.Macro{Body: `\mathrel{` + body + "}"}
	}
	for name, body := range map[string]string{
		"bigtimes":       `\mathop{\Large\times}`,
		"xlongleftarrow": `\xleftarrow`, "xlongrightarrow": `\xrightarrow`,
		"xLongleftarrow": `\xLeftarrow`, "xLongrightarrow": `\xRightarrow`,
		"shoveleft": "", "shoveright": "",
	} {
		commands[name] = untie.Macro{Body: body}
	}
	for name, body := range map[string]string{
		"cramped":         `\boxed{#1}`,
		"crampedsubstack": `\boxed{\substack{#1}}`, "mathmbox": `{\textstyle #1}`,
		"mathmakebox": `{#1}`, "clap": `\mathclap{\text{#1}}`,
		"vdotswithin":      `\mathrel{\mathclap{\vdots}\hphantom{#1}}`,
		"shortvdotswithin": `\mathrel{\mathclap{\vdots}\hphantom{#1}}`,
	} {
		commands[name] = untie.Macro{Body: body, Args: 1}
	}
	for _, pos := range []string{"llap", "clap", "rlap"} {
		commands["cramped"+pos] = untie.Macro{Body: `\math` + pos + `{\boxed{#1}}`, Args: 1}
		commands["text"+pos] = untie.Macro{Body: `\math` + pos + `{\text{#1}}`, Args: 1}
	}
	commands["splitfrac"] = untie.Macro{Body: `\genfrac{}{}{0pt}{1}{#1\qquad}{\qquad #2}`, Args: 2}
	commands["splitdfrac"] = untie.Macro{Body: `\genfrac{}{}{0pt}{0}{#1\qquad}{\qquad #2}`, Args: 2}
}

var (
	emphasis       = regexp.MustCompile(`\\begin\{empheq\}\s*(?:\[([^][]*)\])?\s*\{(equation|gather|align|flalign|multline)(\*?)\}`)
	multlinedWidth = regexp.MustCompile(`\\begin\{multlined\}\s*\[\s*((?:[\d.]*\s*\\(?:line|text|column)width)|(?:[\d.]+\s*(?:em|ex|mu|pt|px|in|cm|mm)))\s*\]`)
	rowEnd         = regexp.MustCompile(`\\(?:crcr|cr|tabularnewline|break|linebreak|newline)\b`)
	plainMatrix    = regexp.MustCompile(`\\([pbBvV]?matrix|cases|array|eqalign|l?eqalignno|displaylines)\s*\{`)
	mathMakeBox    = regexp.MustCompile(`\\(?:(?:math)?makebox|framebox)\s*\[\s*([+-]?(?:\d+(?:\.\d*)?|\.\d+))\s*([a-z]+)\s*\]\s*(?:\[([lcr])\]\s*)?`)
)

func emphasizedEquations(src string) (string, error) {
	var out strings.Builder
	for {
		idx := emphasis.FindStringIndex(src)
		if idx == nil {
			return out.String() + src, nil
		}
		parts := emphasis.FindStringSubmatch(src[idx[0]:idx[1]])
		body, rest, ok := strings.Cut(src[idx[1]:], `\end{empheq}`)
		if !ok {
			return "", errors.New("unclosed empheq environment")
		}
		env := parts[2] + parts[3]
		eq := `\begin{` + env + "}" + body + `\end{` + env + "}"
		var box, left, right string
		for option := range strings.SplitSeq(parts[1], ",") {
			key, value, _ := strings.Cut(option, "=")
			value = strings.TrimSpace(value)
			switch strings.TrimSpace(key) {
			case "box":
				if value != `\fbox` && value != `\boxed` {
					return "", errors.New("unsupported equation frame")
				}
				box = `\boxed`
			case "left", "right":
				value = strings.ReplaceAll(value, `\empheq`, `\`)
				if strings.TrimSpace(key) == "left" {
					left = value
				} else {
					right = value
				}
			case "":
			default:
				return "", errors.New("invalid equation options")
			}
		}
		if left != "" || right != "" {
			if left == "" {
				left = "."
			}
			if right == "" {
				right = "."
			}
			eq = `\left` + left + eq + `\right` + right
		}
		out.WriteString(src[:idx[0]] + box + "{" + eq + "}")
		src = rest
	}
}

func sizedMultlined(src string) (string, error) {
	var out strings.Builder
	for {
		m := multlinedWidth.FindStringSubmatchIndex(src)
		if m == nil {
			return out.String() + src, nil
		}
		body, tail, ok := strings.Cut(src[m[1]:], `\end{multlined}`)
		if !ok {
			return "", errors.New("unclosed multlined environment")
		}
		width := src[m[2]:m[3]]
		body = `\begin{multlined}` + body + `\end{multlined}`
		// Chat has no TeX page width. Relative widths use the natural row width.
		if !strings.HasSuffix(width, "width") {
			body = `\mathmakebox[` + width + "]{" + body + "}"
		}
		out.WriteString(src[:m[0]] + body)
		src = tail
	}
}

func plainArrays(src string) (string, error) {
	var out strings.Builder
	for {
		m := plainMatrix.FindStringSubmatchIndex(src)
		if m == nil {
			return out.String() + src, nil
		}
		env := src[m[2]:m[3]]
		body, tail, ok := group(src[m[1]-1:])
		if !ok {
			return "", errors.New("unclosed matrix argument")
		}
		switch env {
		case "eqalign":
			env = "aligned"
		case "array":
			env = "matrix"
		case "eqalignno", "leqalignno":
			body = numberedAlign(body, env == "leqalignno")
			env = "darray"
		case "displaylines":
			env = "gathered"
		case "cases":
			env = "cases*"
		}
		out.WriteString(src[:m[0]] + `\begin{` + env + "}" + body + `\end{` + env + "}")
		src = tail
	}
}

func sizedMathBoxes(src string) string {
	var out strings.Builder
	for {
		m := mathMakeBox.FindStringSubmatchIndex(src)
		if m == nil {
			return out.String() + src
		}
		tail := src[m[1]:]
		body, rest, ok := group(tail)
		w, err := strconv.ParseFloat(src[m[2]:m[3]], 64)
		if !ok || tail[0] != '{' || err != nil {
			return out.String() + src
		}
		space := func(width float64) string {
			if width == 0 {
				return ""
			}
			return normalizeDimension(`\hspace{` + strconv.FormatFloat(width, 'f', -1, 64) + src[m[4]:m[5]] + "}")
		}
		before, cmd := w/2, `\mathclap`
		if m[6] >= 0 {
			switch src[m[6]] {
			case 'l':
				before, cmd = 0, `\mathrlap`
			case 'r':
				before, cmd = w, `\mathllap`
			}
		}
		prefix := "{"
		if name := controlWord(src[m[0]:]); name != "mathmakebox" {
			body = `\text{` + body + "}"
			if name == "framebox" {
				prefix = `\boxed{`
			}
		}
		out.WriteString(src[:m[0]] + prefix + space(before) + cmd + "{" + body + "}" + space(w-before) + "}")
		src = rest
	}
}

var alignmentHelper = regexp.MustCompile(`\\(Aboxed|adjustlimits|multicolumn)\b\s*`)
var columnSpan = regexp.MustCompile(`^\\multicolumn\s*\{\s*(\d+)\s*\}\s*\{\s*\|*([lcr])\|*\s*\}`)
var limitBase = regexp.MustCompile(`^(\\[A-Za-z]+(?:\\limits)?|[a-zA-Z])\s*_\s*`)
var limitToken = regexp.MustCompile(`^(?:\\(?:[A-Za-z]+|.)|[^\\{}])`)

// Keep a single alignment point for boxed rows. The overlay paints the whole
// equation, while the two columns reserve the natural widths of its halves.
func alignmentNotation(src string) (string, error) {
	var out strings.Builder
	for {
		m := alignmentHelper.FindStringSubmatchIndex(src)
		if m == nil {
			return out.String() + src, nil
		}
		out.WriteString(src[:m[0]])
		rest := src[m[1]:]
		switch src[m[2]:m[3]] {
		case "Aboxed":
			body, tail, ok := group(rest)
			if !ok || rest[0] != '{' {
				return "", errors.New("missing boxed equation")
			}
			i := cellSeparator(body, '&')
			if i == len(body) {
				out.WriteString(`\boxed{` + body + "}")
			} else {
				if body[i] != '&' {
					return "", errors.New("boxed equation must fit on one row")
				}
				left, right := body[:i], body[i+1:]
				out.WriteString(`\mathrlap{\boxed{{` + left + `}\;{` + right + `}}}\hspace{.22em}\hphantom{` + left + `}\;&\hphantom{` + right + `}\hspace{.22em}`)
			}
			src = tail
		case "adjustlimits":
			var ops, subs [2]string
			for i := range ops {
				op := limitBase.FindStringSubmatch(rest)
				if op == nil {
					return "", errors.New("expected operator with lower limit")
				}
				ops[i] = op[1]
				rest = rest[len(op[0]):]
				if strings.HasPrefix(rest, "{") {
					var ok bool
					subs[i], rest, ok = group(rest)
					if !ok {
						return "", errors.New("incomplete lower limit")
					}
				} else if token := limitToken.FindString(rest); token != "" {
					subs[i], rest = token, rest[len(token):]
				} else {
					return "", errors.New("missing lower limit")
				}
				rest = strings.TrimLeft(rest, " \t\n\r")
			}
			for i := range ops {
				op := strings.TrimSuffix(ops[i], `\limits`)
				other := strings.TrimSuffix(ops[1-i], `\limits`)
				placement := `\displaylimits`
				if op != ops[i] {
					placement = `\limits`
				}
				out.WriteString(`\mathop{` + op + `\vphantom{` + other + "}}" + placement + "_{" + subs[i] + `\vphantom{` + subs[1-i] + "}}")
			}
			src = rest
		case "multicolumn":
			spec := columnSpan.FindStringSubmatch(src[m[0]:])
			if spec == nil {
				return "", errors.New("invalid column span")
			}
			count, _ := strconv.Atoi(spec[1])
			body, tail, ok := group(strings.TrimLeft(src[m[0]+len(spec[0]):], " \t\r\n"))
			if !ok || count < 1 || count > limits.MaxTableCells || 3*count > limits.MaxSourceBytes {
				return "", errors.New("invalid multicolumn cell")
			}
			out.WriteString(spec[0] + "{" + body + "}" + strings.Repeat("&{}", count-1))
			src = tail
		}
		if out.Len()+len(src) > limits.MaxSourceBytes {
			return "", errors.New("alignment exceeds layout limits")
		}
	}
}
