package design

import (
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
)

// accentPresets is the original AccentPreset/AccentRoles table: the first
// value is the dark background pair, the second the light one.
var accentPresets = map[string][2]string{
	"gcode": {"#8b7cf6", "#5b43e8"}, "orange": {"#fb923c", "#c2410c"}, "amber": {"#fbbf24", "#a16207"},
	"green": {"#4ade80", "#15803d"}, "cyan": {"#22d3ee", "#0e7490"}, "blue": {"#60a5fa", "#2563eb"}, "pink": {"#f472b6", "#be185d"},
}

// ApplyAccent applies the original AccentPreset/AccentRoles algorithm. Syntax,
// terminal ANSI, status and diff roles remain owned by the chosen theme.
func ApplyAccent(t Tokens, selection string) Tokens {
	values, ok := accentPresets[strings.ToLower(selection)]
	if !ok {
		return t
	}
	index := 1
	if t.Dark {
		index = 0
	}
	primary := ensureContrast(s.Hex(values[index]), t.Background, 3)
	white, black := s.Hex("#ffffff"), s.Hex("#000000")
	on := black
	if contrast(white, primary) >= contrast(black, primary) {
		on = white
	}
	strong := ensureContrast(primary, on, 4.5)
	lightMix, deepMix := float32(.18), float32(.26)
	lightBase := t.Background
	selectionAlpha := float32(.24)
	if t.Dark {
		lightMix = .28
		deepMix = .18
		lightBase = white
		selectionAlpha = .35
	}
	t.Accent = primary
	t.AccentStrong = strong
	t.AccentOn = on
	t.Selection = primary.Alpha(selectionAlpha)
	t.Caret = primary
	t.Glyph = [3]s.Color{sourceMix(primary, lightBase, lightMix), primary, sourceMix(primary, black, deepMix)}
	// The pressed surface keeps the theme's own alpha (1a light, 2e dark) and
	// only takes the user accent's hue, so `active` follows the accent without
	// per-theme overrides.
	t.Active = accentedHue(primary, t.Active)
	return t
}

// accentedHue returns color's hue with base's alpha, which lets a translucent
// theme surface follow the accent without giving up its own transparency.
func accentedHue(color, base s.Color) s.Color {
	// TODO(mygo 1.0): style.Color{…} literals are ignored by style attributes in 1.0 (unexported set flag): use s.RGB, s.RGBA or s.Hex
	return s.Color{R: color.R, G: color.G, B: color.B, A: base.A}
}

func sourceMix(a, b s.Color, amount float32) s.Color {
	mix := func(x, y uint8) uint8 { return uint8(float32(x) + (float32(y)-float32(x))*amount + .5) }
	// TODO(mygo 1.0): style.Color{…} literals are ignored by style attributes in 1.0 (unexported set flag): use s.RGB, s.RGBA or s.Hex
	return s.Color{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: mix(a.A, b.A)}
}

func luminance(c s.Color) float32 {
	linear := func(channel uint8) float32 {
		x := float32(channel) / 255
		if x <= .04045 {
			return x / 12.92
		}
		return float32(math.Pow(float64((x+.055)/1.055), 2.4))
	}
	return .2126*linear(c.R) + .7152*linear(c.G) + .0722*linear(c.B)
}

func contrast(a, b s.Color) float32 {
	if a.A < 255 {
		a = a.Over(b)
	}
	x, y := luminance(a), luminance(b)
	return (max(x, y) + .05) / (min(x, y) + .05)
}

// Readable is the color a role may take when it carries text. A semantic color
// is tuned for marks — an icon, a border, a status dot — where 3:1 suffices;
// as text it has to reach 4.5:1 on every surface a page reads on, so this
// darkens or lightens the hue only as far as that needs. Marks keep the raw
// role, which is why the correction lives at the text site and not in the
// theme: the palette stays the one the source shipped.
func (t Tokens) Readable(color s.Color) s.Color {
	for _, surface := range [...]s.Color{t.Background, t.Card, t.Dialog} {
		color = ensureContrast(color, surface, 4.5)
	}
	return color
}

// ReadableOn is the tone a role takes as text on one surface: it darkens or
// lightens the hue only as far as 4.5:1 needs. Surfaces that are not part of
// the palette — a button's own fill — use it with the color they paint over.
func ReadableOn(color, surface s.Color) s.Color {
	return ensureContrast(color, surface, 4.5)
}

func ensureContrast(color, background s.Color, minimum float32) s.Color {
	if contrast(color, background) >= minimum {
		return color
	}
	black, white := s.Hex("#000000"), s.Hex("#ffffff")
	target := white
	if contrast(black, background) >= contrast(white, background) {
		target = black
	}
	for step := 1; step <= 20; step++ {
		candidate := sourceMix(color, target, float32(step)/20)
		if contrast(candidate, background) >= minimum {
			return candidate
		}
	}
	return target
}
