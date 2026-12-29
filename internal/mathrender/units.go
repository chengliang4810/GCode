package mathrender

import (
	"regexp"
	"strings"
)

var unitSymbols = map[string]string{
	"metre": "m", "meter": "m", "second": "s", "gram": "g", "kilogram": "kg", "ampere": "A",
	"kelvin": "K", "mole": "mol", "candela": "cd", "litre": "L", "liter": "L",
	"hertz": "Hz", "newton": "N", "pascal": "Pa", "joule": "J", "watt": "W", "coulomb": "C", "volt": "V",
	"farad": "F", "ohm": `\Omega`, "siemens": "S", "weber": "Wb", "tesla": "T", "henry": "H", "radian": "rad",
	"degree": `{}^\circ`, "degreeCelsius": `{}^\circ C`, "celsius": `{}^\circ C`, "minute": "min", "hour": "h", "day": "d",
	"lumen": "lm", "lux": "lx", "electronvolt": "eV", "becquerel": "Bq", "gray": "Gy", "sievert": "Sv",
	"steradian": "sr", "katal": "kat", "min": "min", "h": "h", "d": "d", "arcminute": `{}^\prime`, "arcsecond": `{}^{\prime\prime}`,
	"percent": `\%`, "angstrom": "Å", "bar": "bar", "tonne": "t", "hectare": "ha", "dalton": "Da",
	"atomicmassunit": "u", "astronomicalunit": "au", "neper": "Np", "bel": "B", "decibel": "dB",
	"bit": "bit", "byte": "B", "clight": `\mathit{c}`, "kWh": `kW\,h`, "mAh": `mA\,h`,
}
var unitPrefixes = map[string]string{
	"quecto": "q", "ronto": "r", "yocto": "y", "zepto": "z", "atto": "a", "femto": "f",
	"pico": "p", "nano": "n", "micro": `\mu `, "milli": "m", "centi": "c", "deci": "d",
	"deca": "da", "deka": "da", "hecto": "h", "kilo": "k", "mega": "M", "giga": "G", "tera": "T",
	"peta": "P", "exa": "E", "zetta": "Z", "yotta": "Y", "ronna": "R", "quetta": "Q",
	"kibi": "Ki", "mebi": "Mi", "gibi": "Gi", "tebi": "Ti", "pebi": "Pi", "exbi": "Ei",
}

// Shorthands only apply inside a unit, so \m, \s and \km cannot change
// the meaning of a command elsewhere in a formula.
var shortUnit = regexp.MustCompile(`^(da|[qryzafpnumcdhkMGTPEZYRQ]|[KMGTPE]i)?(m|s|g|mol|cd|Hz|Pa|N|J|W|C|V|A|F|S|Wb|T|H|K|L|l|rad|sr|lm|lx|eV|Bq|Gy|Sv|kat|B|bit|ohm)$`)
var unitExponent = regexp.MustCompile(`^\^\s*(?:\{\s*([+-]?\d+)\s*\}|([+-]?\d+))`)

func unitSymbol(name string) string {
	if symbol, ok := unitSymbols[name]; ok {
		return symbol
	}
	m := shortUnit.FindStringSubmatch(name)
	if m == nil {
		return ""
	}
	pre, symbol := m[1], m[2]
	if pre == "u" {
		pre = `\mu `
	}
	if symbol == "ohm" {
		symbol = `\Omega`
	}
	return pre + symbol
}

type unitFactor struct {
	symbol, power, before string
	per                   bool
}

func (u unitFactor) tex(inverse bool) string {
	p := u.power
	if inverse {
		if p == "" {
			p = "1"
		}
		if strings.HasPrefix(p, "-") {
			p = p[1:]
		} else {
			p = "-" + strings.TrimPrefix(p, "+")
		}
	}
	if p == "" || p == "1" {
		return u.symbol
	}
	return u.symbol + "^{" + p + "}"
}

func unitText(src, mode string) (string, bool) {
	src = strings.TrimSpace(src)
	if !strings.HasPrefix(src, `\`) || strings.HasPrefix(src, `\%`) {
		return `\mathrm{` + src + "}", true
	}
	var factors []unitFactor
	var next unitFactor
	for src != "" {
		if src[0] == '^' {
			m := unitExponent.FindStringSubmatch(src)
			if m == nil || len(factors) == 0 {
				return "", false
			}
			factors[len(factors)-1].power = m[1] + m[2]
			src = strings.TrimSpace(src[len(m[0]):])
			continue
		}
		if strings.HasPrefix(src, `\,`) {
			src = strings.TrimSpace(src[2:])
			continue
		}
		if src[0] == '/' || src[0] == '.' {
			if src[0] == '/' {
				next.per = true
			}
			src = strings.TrimSpace(src[1:])
			continue
		}
		name := controlWord(src)
		if name == "" {
			return "", false
		}
		src = strings.TrimSpace(src[1+len(name):])
		switch name {
		case "per":
			next.per = true
		case "cdot", "times":
			if len(factors) == 0 || src == "" {
				return "", false
			}
			next.before = `\` + name + " "
		case "square", "cubic":
			next.power = "2"
			if name == "cubic" {
				next.power = "3"
			}
		case "squared", "cubed", "tothe", "raiseto":
			power := "2"
			if name == "cubed" {
				power = "3"
			}
			if name == "tothe" || name == "raiseto" {
				var ok bool
				power, src, ok = group(src)
				if !ok || power == "" {
					return "", false
				}
				src = strings.TrimSpace(src)
			}
			if name == "raiseto" {
				next.power = power
			} else if len(factors) > 0 {
				factors[len(factors)-1].power = power
			} else {
				return "", false
			}
		default:
			if p, ok := unitPrefixes[name]; ok {
				next.symbol += p
				continue
			}
			symbol := unitSymbol(name)
			if symbol == "" {
				return "", false
			}
			next.symbol += symbol
			factors = append(factors, next)
			next = unitFactor{}
		}
	}
	if next != (unitFactor{}) || len(factors) == 0 {
		return "", false
	}
	var top, bottom strings.Builder
	denominators := 0
	for _, u := range factors {
		target := &top
		if u.per && mode != "power" {
			target = &bottom
			denominators++
		}
		if target.Len() > 0 {
			switch {
			case target == &bottom && mode == "repeated-symbol":
				target.WriteString("/")
			case u.before != "":
				target.WriteString(u.before)
			default:
				target.WriteString(`\,`)
			}
		}
		target.WriteString(u.tex(u.per && mode == "power"))
	}
	body := top.String()
	if denominators > 0 {
		if body == "" {
			body = "1"
		}
		den := bottom.String()
		switch mode {
		case "fraction":
			body = `\frac{` + body + "}{" + den + "}"
		case "symbol", "repeated-symbol":
			if mode == "symbol" && denominators > 1 {
				den = "(" + den + ")"
			}
			body += "/" + den
		}
	}
	return `\mathrm{` + body + "}", true
}

var numberPower = regexp.MustCompile(`^((?:[+-]?\d+(?:[.,]\d*)?|[+-]?[.,]\d+)(?:\(\d+\))?)?[eEdD]([+-]?\d+)$`)

func magnitude(src string) string {
	s := strings.TrimSpace(src)
	sign := ""
	if strings.HasPrefix(s, "+-") || strings.HasPrefix(s, "-+") {
		sign = `\pm `
		if s[0] == '-' {
			sign = `\mp `
		}
		s = s[2:]
	}
	if m := numberPower.FindStringSubmatch(s); m != nil {
		mantissa := strings.Replace(m[1], ",", ".", 1)
		if mantissa != "" {
			mantissa += `\times `
		}
		return sign + mantissa + "10^{" + strings.TrimPrefix(m[2], "+") + "}"
	}
	return sign + strings.Replace(s, ",", ".", 1)
}

func angle(src string) (string, bool) {
	parts := strings.Split(src, ";")
	if len(parts) > 3 {
		return "", false
	}
	marks := [...]string{`^{\circ}`, `^{\prime}`, `^{\prime\prime}`}
	var out strings.Builder
	for i, p := range parts {
		if strings.TrimSpace(p) != "" {
			out.WriteString(magnitude(p) + marks[i])
		}
	}
	return out.String(), out.Len() > 0
}

// \qty with a second group denotes a measurement. A single argument
// or paired delimiters keep their physics meaning.
func measurement(word, rest string) (string, string, bool) {
	switch word {
	case "si", "unit", "ang", "num", "qty", "SI", "numrange", "qtyrange", "SIrange", "numlist", "qtylist", "SIlist", "numproduct", "qtyproduct":
	default:
		return "", "", false
	}
	per := "power"
	if strings.HasPrefix(rest, "[") {
		option, tail, ok := group(rest)
		if !ok {
			return "", "", false
		}
		key, value, ok := strings.Cut(option, "=")
		if !ok || strings.TrimSpace(key) != "per-mode" {
			return "", "", false
		}
		per = strings.TrimSpace(value)
		switch per {
		case "power", "fraction", "symbol", "repeated-symbol":
		default:
			return "", "", false
		}
		rest = strings.TrimLeft(tail, " \t\r\n")
	}
	take := func() (string, bool) {
		if !strings.HasPrefix(rest, "{") {
			return "", false
		}
		body, tail, ok := group(rest)
		rest = tail
		return body, ok
	}
	first, ok := take()
	if !ok {
		return "", "", false
	}
	if word == "ang" {
		rendered, ok := angle(first)
		return rendered, rest, ok
	}
	if word == "si" || word == "unit" {
		rendered, ok := unitText(first, per)
		return rendered, rest, ok
	}
	values := []string{first}
	sep := ""
	switch {
	case strings.HasSuffix(word, "range"):
		rest = strings.TrimLeft(rest, " \t\r\n")
		end, ok := take()
		if !ok {
			return "", "", false
		}
		values = append(values, end)
		sep = `\text{ to }`
	case strings.HasSuffix(word, "list"):
		values = strings.Split(first, ";")
		sep = ","
	case strings.HasSuffix(word, "product"):
		values = strings.Split(first, "x")
		sep = `\times `
	}
	unit := ""
	if !strings.HasPrefix(word, "num") {
		rest = strings.TrimLeft(rest, " \t\r\n")
		src, ok := take()
		if !ok {
			return "", "", false
		}
		unit, ok = unitText(src, per)
		if !ok {
			return "", "", false
		}
		switch strings.TrimSpace(src) {
		case `\degree`, `\arcminute`, `\arcsecond`:
		default:
			unit = `\,` + unit
		}
	}
	var out strings.Builder
	for i, v := range values {
		if strings.TrimSpace(v) == "" || out.Len()+len(unit) > limits.MaxSourceBytes {
			return "", "", false
		}
		if i > 0 {
			if sep == "," && i == len(values)-1 {
				out.WriteString(`\text{ and }`)
			} else {
				out.WriteString(sep)
			}
		}
		out.WriteString(magnitude(v))
		out.WriteString(unit)
	}
	return "{" + out.String() + "}", rest, true
}
