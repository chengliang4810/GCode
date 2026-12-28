package design

import (
	"testing"

	s "github.com/egoist/mygo/style"
)

// A semantic color is tuned for marks, where 3:1 is enough. When it carries
// text it has to stay readable on every surface a page reads on, and the
// correction must reach 4.5:1 without changing the hue's role.
func TestReadableTonesReachTextContrastInEveryTheme(t *testing.T) {
	for _, variant := range Themes() {
		palette := Palette(variant.ID, variant.Appearance == "dark")
		for name, role := range map[string]s.Color{
			"danger": palette.Danger, "warning": palette.Warning,
			"success": palette.Success, "accent": palette.Accent,
		} {
			readable := palette.Readable(role)
			for surfaceName, surface := range map[string]s.Color{
				"background": palette.Background, "card": palette.Card, "dialog": palette.Dialog,
			} {
				if got := contrast(readable, surface); got < 4.5 {
					t.Errorf("%s %s on %s: %g, want at least 4.5", variant.ID, name, surfaceName, got)
				}
			}
			// The correction may only move the tone toward black or white; the
			// role itself never changes.
			if readable == role {
				continue
			}
			if distance(readable, role) > distance(s.Hex("#ffffff"), role) && distance(readable, role) > distance(s.Hex("#000000"), role) {
				t.Errorf("%s %s was corrected away from its hue", variant.ID, name)
			}
		}
	}
}

func TestPrimaryFeedbackUsesThemeAccent(t *testing.T) {
	presets := []string{""}
	for preset := range accentPresets {
		presets = append(presets, preset)
	}
	for _, variant := range Themes() {
		for _, preset := range presets {
			palette := ApplyAccent(Palette(variant.ID, variant.Appearance == "dark"), preset)
			theme := palette.UI()
			if theme.Accent != palette.Accent || theme.AccentText != palette.AccentOn ||
				theme.AccentHover != palette.AccentStrong || theme.AccentPressed != palette.AccentStrong {
				t.Errorf("%s accent %q: button feedback overrides the theme", variant.ID, preset)
			}
			for state, fill := range map[string]s.Color{
				"normal": theme.Accent, "hover": theme.AccentHover, "pressed": theme.AccentPressed,
			} {
				if ratio := contrast(theme.AccentText, fill); ratio < 4.5 {
					t.Errorf("%s accent %q %s: contrast %.2f, want at least 4.5", variant.ID, preset, state, ratio)
				}
			}
		}
	}
}

// distance is how far a color sits from another, channel by channel.
func distance(a, b s.Color) int {
	sum := 0
	for _, pair := range [][2]int{{int(a.R), int(b.R)}, {int(a.G), int(b.G)}, {int(a.B), int(b.B)}} {
		sum += abs(pair[0] - pair[1])
	}
	return sum
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestTranscriptReadingContrast(t *testing.T) {
	for _, v := range Themes() {
		p := Palette(v.ID, v.Appearance == "dark")
		for _, pair := range []struct {
			name   string
			fg, bg s.Color
		}{
			{"reply", p.ReplyText(), p.Background},
			{"inline code", p.ReplyInlineCode(), p.CodeWash.Over(p.Background)},
			{"activity", p.TranscriptSecondary(), p.Background},
			{"navigation", p.NavigationText(), SidebarTone(p).Over(p.Shell)},
			{"language", p.TranscriptSecondary(), p.TranscriptCodeSurface()},
		} {
			if ratio := contrast(pair.fg, pair.bg); ratio < 4.5 {
				t.Errorf("%s %s contrast %.2f", p.ID, pair.name, ratio)
			}
		}
		if v.FamilyID == "gcode" {
			if !(contrast(p.Text, p.Background) > contrast(p.ReplyText(), p.Background) && contrast(p.ReplyText(), p.Background) > contrast(p.TranscriptSecondary(), p.Background)) {
				t.Errorf("%s: strong, body and activity must differ in emphasis", v.ID)
			}
		}
	}
}
