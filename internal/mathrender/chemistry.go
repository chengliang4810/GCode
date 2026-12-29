package mathrender

import (
	"regexp"
	"strings"
)

// Only an unbranched chain of atoms is equivalent to a chemical formula.
// Other ChemFig drawings have a separate geometry and remain source.
var linearChain = regexp.MustCompile(`\\chemfig\{[A-Za-z0-9]+(?:[-=~][A-Za-z0-9]+)+\}`)
var chainBonds = strings.NewReplacer("-", `\bond{-}`, "=", `\bond{=}`, "~", `\bond{3}`)

func chainFormula(src string) string {
	return `\ce{` + chainBonds.Replace(src[len(`\chemfig{`):])
}

var chemBar = regexp.MustCompile(`\\bar\{[^{}]+\}`)

var physicalUnit = regexp.MustCompile(`\\pu\s*\{\s*([+-]?(?:\d+(?:[.,]\d*)?|[.,]\d+)(\(\d+\))?(?:[eE][+-]?\d+)?)\s*([^{}]*)\}`)
var unitPower = regexp.MustCompile(`([[:alpha:]µΩ°])\^?([+-]?\d+)`)

// Keep the upstream physical-unit grammar except for uncertainty
// digits and the double slash that requests a stacked fraction.
func physicalQuantity(src string) string {
	parts := physicalUnit.FindStringSubmatch(src)
	top, bottom, frac := strings.Cut(parts[3], "//")
	if parts[2] == "" && !frac {
		return src
	}
	number := magnitude(parts[1])
	units := func(s string) string {
		s = strings.Join(strings.Fields(s), `\,`)
		s = unitPower.ReplaceAllString(s, `$1^{$2}`)
		s = strings.NewReplacer("*", `\cdot `, ".", `\cdot `).Replace(s)
		return `\mathrm{` + s + "}"
	}
	if frac {
		if strings.TrimSpace(top) == "" || strings.TrimSpace(bottom) == "" {
			return src
		}
		return "{" + number + `\,\frac{` + units(top) + "}{" + units(bottom) + "}}"
	}
	if strings.TrimSpace(top) != "" {
		number += `\,` + units(top)
	}
	return "{" + number + "}"
}

var complexProduct = regexp.MustCompile(`((?:->|=>|<-|<=)\s+)(\[[^][\n]+\])(\^|_|[0-9]*[+-]|\s*$)`)
var temperature = regexp.MustCompile(`([0-9])\s*~?\s*(?:\^\\circ\b|°)\s*([CF])\b`)

func chemistryNotation(src string) string {
	var out strings.Builder
	for {
		before, rest, ok := strings.Cut(src, `\ce{`)
		if !ok {
			return out.String() + src
		}
		body, tail, ok := group("{" + rest)
		if !ok {
			return out.String() + src
		}
		out.WriteString(before + `\ce{`)
		parts := strings.Split(body, "$")
		for i := 0; i < len(parts); i += 2 {
			// Keep a charged product from being read as an arrow label.
			parts[i] = complexProduct.ReplaceAllString(parts[i], "$1{$2}$3")
			parts[i] = temperature.ReplaceAllString(parts[i], `$1$$\,{}^\circ\mathrm{$2}$$`)
			parts[i] = chemBar.ReplaceAllStringFunc(parts[i], func(bar string) string { return "$" + bar + "$" })
		}
		out.WriteString(strings.Join(parts, "$") + "}")
		src = tail
	}
}

// mhchem permits embedded math between atoms. Dashes in a partial bond
// occupy the same advance as a regular bond, regardless of the line count.
var chemicalBonds = func() *strings.Replacer {
	line := func(at string, dashed bool) string {
		if !dashed {
			return `\rule[` + at + `em]{.72em}{.04em}`
		}
		dash := `\rule[` + at + `em]{.18em}{.04em}`
		return dash + `\kern.09em` + dash + `\kern.09em` + dash
	}
	triple := func(dashedTop bool) string {
		return `$\mathrlap{` + line(".43", dashedTop) + `}\mathrlap{` + line(".03", false) + "}" + line(".23", !dashedTop) + "$"
	}
	return strings.NewReplacer(
		`\bond{~}`, "$"+line(".23", true)+"$",
		`\bond{~-}`, `$\mathrlap{`+line(".33", true)+"}"+line(".13", false)+"$",
		`\bond{~--}`, triple(true), `\bond{~=}`, triple(true),
		`\bond{-~-}`, triple(false),
		`\bond{....}`, `${\cdot}{\cdot}{\cdot}{\cdot}$`,
		`\bond{<}`, `${<}$`, `\bond{>}`, `${>}$`,
	)
}()
