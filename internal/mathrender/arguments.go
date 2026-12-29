package mathrender

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

var (
	unicodeHex     = regexp.MustCompile(`\\unicode\s*\{(?:[xX]|0[xX])([0-9A-Fa-f]{1,6})\}`)
	unicodeDecimal = regexp.MustCompile(`\\unicode\s*\{([0-9]{1,7})\}`)
	adjustedRoot   = regexp.MustCompile(`\\sqrt\s*\[((?:\\(?:leftroot|uproot)\{-?\d{1,3}\}\s*)+)([^][]+)\]`)
	rootShift      = regexp.MustCompile(`\\(leftroot|uproot)\{(-?\d+)\}`)
	equationName   = regexp.MustCompile(`\\(eqref|ref|refeq|tag\*?|label)\s*\{([^{}\\]+)\}`)
	starCases      = regexp.MustCompile(`\\begin\{(d?r?cases)\*\}`)
)

func rootIndex(src string) string {
	parts := adjustedRoot.FindStringSubmatch(src)
	index := parts[2]
	for _, m := range rootShift.FindAllStringSubmatch(parts[1], -1) {
		if m[1] == "leftroot" {
			index += `\mkern` + m[2] + `mu`
		} else {
			v, _ := strconv.Atoi(m[2])
			index = `\raisebox{` + strconv.FormatFloat(float64(v)/18, 'f', 5, 64) + `em}{$\scriptscriptstyle ` + index + `$}`
		}
	}
	return `\sqrt[` + index + `]`
}

// Math blocks have no document-wide counters. Use an explicit tag on the
// same row when available, otherwise preserve the author's reference key.
func equationReferences(src string) map[string]string {
	if !strings.Contains(src, `\eqref`) && !strings.Contains(src, `\ref`) {
		return nil
	}
	refs := make(map[string]string)
	for _, row := range strings.Split(src, `\\`) {
		var tag, label string
		for _, m := range equationName.FindAllStringSubmatch(row, -1) {
			switch m[1] {
			case "label":
				label = m[2]
			case "tag", "tag*":
				tag = m[2]
			case "eqref", "ref", "refeq":
				if refs[m[2]] == "" {
					refs[m[2]] = m[2]
				}
			}
		}
		if label != "" && tag != "" {
			refs[label] = tag
		}
	}
	return refs
}

func textCases(source string) (string, error) {
	var out strings.Builder
	for {
		m := starCases.FindStringSubmatchIndex(source)
		if m == nil {
			return out.String() + source, nil
		}
		env := source[m[2]:m[3]]
		body, rest, ok := strings.Cut(source[m[1]:], `\end{`+env+`*}`)
		if !ok {
			return "", errors.New("unclosed cases environment")
		}
		out.WriteString(source[:m[0]] + `\begin{` + env + `}`)
		for body != "" {
			i := cellSeparator(body, '&')
			out.WriteString(body[:i])
			if i == len(body) {
				break
			}
			if body[i] == '&' {
				body = body[i+1:]
				i = cellSeparator(body, '&')
				out.WriteString(`&\text{` + strings.TrimSpace(body[:i]) + "}")
				if i == len(body) {
					break
				}
				if body[i] == '&' {
					return "", errors.New("too many cases columns")
				}
			}
			out.WriteString(`\\`)
			body = body[i+2:]
		}
		out.WriteString(`\end{` + env + `}`)
		source = rest
	}
}

var physicsCommand = regexp.MustCompile(`\\(?:[fp]?dv|(?:[fp]|functional|partial)?derivative|dd|differential|var|variation|v[bau]|vector(?:bold|arrow|unit)|s?mqty|quantity|(?:small)?matrixquantity|ev|expval|expectationvalue|braket|si|unit|ang|(?:num|qty|SI)(?:range|list|product)?|qq(?:text)?)\b`)

func physics(src string, depth int) string {
	if depth >= limits.MaxNesting || !physicsCommand.MatchString(src) {
		return src
	}
	var out strings.Builder
	for i := 0; i < len(src); {
		if src[i] != '\\' {
			out.WriteByte(src[i])
			i++
			continue
		}
		word := controlWord(src[i:])
		end := min(len(src), i+1+max(1, len(word)))
		switch word {
		case "derivative":
			word = "dv"
		case "partialderivative", "pderivative":
			word = "pdv"
		case "functionalderivative", "fderivative":
			word = "fdv"
		case "variation":
			word = "var"
		case "differential":
			word = "dd"
		case "vectorbold":
			word = "vb"
		case "vectorarrow":
			word = "va"
		case "vectorunit":
			word = "vu"
		case "quantity":
			word = "qty"
		case "matrixquantity":
			word = "mqty"
		case "smallmatrixquantity":
			word = "smqty"
		case "ev", "expectationvalue":
			word = "expval"
		}
		rest := strings.TrimLeft(src[end:], " \t\r\n")
		if word != "dv" && word != "pdv" && word != "fdv" && word != "dd" && word != "var" {
			if (word == "qq" || word == "qqtext") && strings.HasPrefix(rest, "*") {
				out.WriteString(`\qqstar`)
				i = len(src) - len(rest) + 1
				continue
			}
			if replacement, tail, ok := measurement(word, rest); ok {
				out.WriteString(replacement)
				i = len(src) - len(tail)
				continue
			}
			if replacement, tail, ok := quantity(word, rest); ok {
				out.WriteString(physics(replacement, depth+1))
				i = len(src) - len(tail)
				continue
			}
			out.WriteString(src[i:end])
			i = end
			continue
		}
		op := `\mathrm{d}`
		if word == "pdv" {
			op = `\partial`
		} else if word == "fdv" || word == "var" {
			op = `\delta`
		}
		star := strings.HasPrefix(rest, "*")
		if star {
			rest = strings.TrimLeft(rest[1:], " \t\r\n")
		}
		power := ""
		if strings.HasPrefix(rest, "[") {
			order, tail, ok := group(rest)
			if !ok || order == "" {
				return src
			}
			power = "^{" + order + "}"
			rest = strings.TrimLeft(tail, " \t\r\n")
		}
		if word == "dd" || word == "var" {
			out.WriteString(op + power)
			i = len(src) - len(rest)
			continue
		}
		var args []string
		for len(args) < 3 && strings.HasPrefix(rest, "{") {
			arg, tail, ok := group(rest)
			if !ok {
				return src
			}
			args = append(args, "{"+physics(arg, depth+1)+"}")
			rest = strings.TrimLeft(tail, " \t\r\n")
			if len(args) == 2 && (word != "pdv" || power != "") {
				break
			}
		}
		if len(args) == 0 {
			return src
		}
		function, variable := "", args[0]
		if len(args) > 1 {
			function, variable = args[0], args[1]
		}
		bottom := op + variable + power
		if len(args) == 3 {
			bottom += `\,` + op + args[2]
			power = "^2"
		}
		top := op + power + function
		if star {
			out.WriteString("{" + top + "}/{" + bottom + "}")
		} else {
			out.WriteString(`\frac{` + top + "}{" + bottom + "}")
		}
		i = len(src) - len(rest)
	}
	return out.String()
}

func matrixBody(prefix, body string, small bool) string {
	if small {
		inner := `\begin{smallmatrix}` + body + `\end{smallmatrix}`
		switch prefix {
		case "p":
			return `\left(` + inner + `\right)`
		case "b":
			return `\left[` + inner + `\right]`
		case "v":
			return `\left|` + inner + `\right|`
		}
		return inner
	}
	env := "{" + prefix + "matrix}"
	return `\begin` + env + body + `\end` + env
}

func quantity(word, rest string) (string, string, bool) {
	switch word {
	case "vb", "va", "vu":
		if arg, ok := strings.CutPrefix(rest, "*"); ok {
			b, tail, ok := group(strings.TrimLeft(arg, " \t\r\n"))
			if ok {
				b = `\boldsymbol{` + b + "}"
				if word == "va" {
					b = `\vec{` + b + "}"
				}
				if word == "vu" {
					b = `\hat{` + b + "}"
				}
				return b, tail, true
			}
		}
		return "", "", false
	case "mqty", "smqty":
		rest = strings.TrimLeft(strings.TrimPrefix(rest, "*"), " \t\r\n")
	case "qty", "braket", "expval":
	default:
		return "", "", false
	}
	body, tail, ok := group(rest)
	if !ok {
		return "", "", false
	}
	if rest[0] == '{' && strings.HasPrefix(strings.TrimLeft(tail, " \t\r\n"), "{") {
		second, after, ok := group(strings.TrimLeft(tail, " \t\r\n"))
		if !ok {
			return "", "", false
		}
		switch word {
		case "expval":
			return `\expectation{` + body + "}{" + second + "}", after, true
		case "braket":
			return `\innerproduct{` + body + "}{" + second + "}", after, true
		}
	}
	left, right, prefix := `\{`, `\}`, ""
	switch rest[0] {
	case '(':
		left, right, prefix = "(", ")", "p"
	case '[':
		left, right, prefix = "[", "]", "b"
	case '|':
		left, right, prefix = "|", "|", "v"
	}
	switch word {
	case "qty":
		return `\left` + left + body + `\right` + right, tail, true
	case "mqty", "smqty":
		return matrixBody(prefix, body, word == "smqty"), tail, true
	}
	return "", "", false
}
