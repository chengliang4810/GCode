package mathrender

import (
	"strings"

	"github.com/caelyreth/untie"
	"github.com/caelyreth/untie/ir"
)

var alphabets = map[string]ir.Variant{
	"bffrak": ir.VariantBoldFraktur, "bfscr": ir.VariantBoldScript, "bfcal": ir.VariantBoldScript,
	"bfsf": ir.VariantBoldSans, "bfsfup": ir.VariantBoldSans, "bfsfit": ir.VariantBoldSans, "sfit": ir.VariantSans,
}

func addAlphabets(commands map[string]untie.Macro) {
	for style, command := range map[string]string{
		"rm": "mathrm", "up": "mathrm", "normal": "mathnormal", "bf": "mathbf", "bfup": "mathbf",
		"it": "mathit", "bfit": "boldsymbol", "bb": "mathbb", "frak": "mathfrak", "cal": "mathcal",
		"scr": "mathscr", "sf": "mathsf", "sfup": "mathsf", "tt": "mathtt",
	} {
		macro := untie.Macro{Body: `\` + command + `{#1}`, Args: 1}
		commands["sym"+style] = macro
		if "math"+style != command {
			commands["math"+style] = macro
		}
	}
	for style := range alphabets {
		macro := untie.Macro{Body: `\boxed{#1}`, Args: 1}
		commands["sym"+style], commands["math"+style] = macro, macro
	}
}

func applyAlphabet(box *ir.Box, command string) bool {
	suffix := strings.TrimPrefix(strings.TrimPrefix(command, "math"), "sym")
	variant, ok := alphabets[suffix]
	if !ok {
		return false
	}
	box.HasBorder, box.Padding = false, [4]ir.Length{}
	ir.Walk(box.Body, func(n ir.Node) bool {
		g, ok := n.(*ir.Glyph)
		if !ok || g.Variant != ir.VariantAuto {
			return true
		}
		g.Variant = variant
		// OpenType defines separate italic sans alphabets. The IR only
		// has upright sans styles, which also supply their digits.
		if (suffix == "sfit" || suffix == "bfsfit") && len(g.Text) == 1 {
			b := g.Text[0]
			upper, lower := '𝘈', '𝘢'
			if suffix == "bfsfit" {
				upper, lower = '𝘼', '𝙖'
			}
			switch {
			case b >= 'A' && b <= 'Z':
				g.Text, g.Variant = string(upper+rune(b-'A')), ir.VariantNormal
			case b >= 'a' && b <= 'z':
				g.Text, g.Variant = string(lower+rune(b-'a')), ir.VariantNormal
			}
		}
		return true
	})
	return true
}
