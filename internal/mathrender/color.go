package mathrender

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/caelyreth/untie/ir"
	"golang.org/x/image/colornames"
)

var colorSpec = regexp.MustCompile(`\\(?:(?:text)?color|f?colorbox)\s*(?:\[([a-zA-Z]+)\]\s*)?\{([^{}]+)\}`)
var frameFill = regexp.MustCompile(`^\s*(?:\[([a-zA-Z]+)\]\s*)?\{([^{}]+)\}`)

func explicitColor(model, spec string) (ir.RGBA, bool) {
	spec = strings.TrimSpace(spec)
	var c ir.RGBA
	c.A = 255
	switch model {
	case "", "named", "HTML":
		if model != "HTML" && !strings.HasPrefix(spec, "#") {
			v, ok := colornames.Map[strings.ToLower(spec)]
			return ir.RGBA{R: v.R, G: v.G, B: v.B, A: v.A}, ok
		}
		spec = strings.TrimPrefix(spec, "#")
		if len(spec) == 3 || len(spec) == 4 {
			var hex strings.Builder
			for _, r := range spec {
				hex.WriteRune(r)
				hex.WriteRune(r)
			}
			spec = hex.String()
		}
		v, err := strconv.ParseUint(spec, 16, 32)
		if err != nil || len(spec) != 6 && len(spec) != 8 {
			return c, false
		}
		if len(spec) == 8 {
			c.A = uint8(v)
			v >>= 8
		}
		c.R, c.G, c.B = uint8(v>>16), uint8(v>>8), uint8(v)
	case "rgb", "RGB", "gray", "cmyk":
		components := strings.Split(spec, ",")
		count := 3
		if model == "gray" {
			count = 1
		} else if model == "cmyk" {
			count = 4
		}
		if len(components) != count {
			return c, false
		}
		var values [4]float64
		for i, part := range components {
			n, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
			if model == "RGB" {
				if n != math.Trunc(n) {
					return c, false
				}
				n /= 255
			}
			if err != nil || !(n >= 0 && n <= 1) {
				return c, false
			}
			values[i] = n
		}
		if model == "gray" {
			values[1], values[2] = values[0], values[0]
		} else if model == "cmyk" {
			for i := range 3 {
				values[i] = max(0, 1-values[i]-values[3])
			}
		}
		channel := func(n float64) uint8 { return uint8(math.Round(255 * n)) }
		c.R, c.G, c.B = channel(values[0]), channel(values[1]), channel(values[2])
	default:
		return c, false
	}
	return c, true
}

func colorNotation(src string) (string, error) {
	var out strings.Builder
	write := func(model, spec string) error {
		c, ok := explicitColor(model, spec)
		if !ok {
			return fmt.Errorf("invalid math color %q", spec)
		}
		fmt.Fprintf(&out, "{#%02x%02x%02x%02x}", c.R, c.G, c.B, c.A)
		return nil
	}
	for {
		idx := colorSpec.FindStringIndex(src)
		if idx == nil {
			return out.String() + src, nil
		}
		token := src[idx[0]:idx[1]]
		p := colorSpec.FindStringSubmatch(token)
		name := controlWord(token)
		out.WriteString(src[:idx[0]] + `\` + name)
		src = src[idx[1]:]
		if err := write(p[1], p[2]); err != nil {
			return "", err
		}
		if name == "fcolorbox" {
			m := frameFill.FindStringSubmatch(src)
			if m == nil {
				return "", fmt.Errorf("missing frame fill")
			}
			model := m[1]
			if model == "" {
				model = p[1]
			}
			if err := write(model, m[2]); err != nil {
				return "", err
			}
			src = src[len(m[0]):]
		}
	}
}
