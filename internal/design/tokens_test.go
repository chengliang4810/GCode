package design

import (
	"maps"
	"slices"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// activeAlpha is the theme-owned alpha of `colors.active`: 1a in light
// variants, 2e in dark ones. An accent may change its hue, never its alpha.
func activeAlpha(dark bool) uint8 {
	if dark {
		return 0x2e
	}
	return 0x1a
}

func mutedRoles(t Tokens) [3]s.Color {
	return [3]s.Color{t.DangerMuted, t.WarningMuted, t.SuccessMuted}
}

var mutedRoleKeys = [3]string{"dangerMuted", "warningMuted", "successMuted"}

func TestAccentMatrixDerivesActiveHueAndKeepsThemeRoles(t *testing.T) {
	presets := slices.Sorted(maps.Keys(accentPresets))
	if len(presets) != 7 {
		t.Fatalf("accent preset table has %d entries, want 7", len(presets))
	}
	themes := Themes()
	corrected := 0
	for _, variant := range themes {
		dark := variant.Appearance == "dark"
		original := Palette(variant.ID, dark)
		if got := original.Active.A; got != activeAlpha(dark) {
			t.Errorf("%s: theme active alpha is %#x, want %#x", variant.ID, got, activeAlpha(dark))
		}
		for _, preset := range presets {
			accented := ApplyAccent(original, preset)
			index := 1
			if dark {
				index = 0
			}
			if accented.Accent != s.Hex(accentPresets[preset][index]) {
				corrected++
			}
			t.Run(variant.ID+"/"+preset, func(t *testing.T) {
				// 9.3: the pressed surface keeps the theme alpha and takes the
				// corrected accent's hue, so all 30 themes follow all 7 accents.
				if accented.Active.A != original.Active.A {
					t.Fatalf("active alpha drifted: %#x -> %#x", original.Active.A, accented.Active.A)
				}
				if accented.Active.R != accented.Accent.R || accented.Active.G != accented.Accent.G || accented.Active.B != accented.Accent.B {
					t.Fatalf("active hue (%d,%d,%d) does not follow the corrected accent (%d,%d,%d)",
						accented.Active.R, accented.Active.G, accented.Active.B, accented.Accent.R, accented.Accent.G, accented.Accent.B)
				}
				if got := contrast(accented.Accent, accented.Background); got < 3 {
					t.Fatalf("accent contrast against the background is %.2f, want >= 3", got)
				}
				// The muted semantic roles stay owned by the theme.
				for i, got := range mutedRoles(accented) {
					want := s.Hex(variant.Colors[mutedRoleKeys[i]])
					if got == (s.Color{}) {
						t.Fatalf("%s is unpainted", mutedRoleKeys[i])
					}
					if got != want || got != mutedRoles(original)[i] {
						t.Fatalf("%s is %v, want the unchanged theme role %v", mutedRoleKeys[i], got, want)
					}
				}
			})
		}
	}
	if corrected == 0 {
		t.Log("no preset needed contrast correction on the current backgrounds")
	}
	t.Logf("checked %d theme/accent combinations, %d of them contrast-corrected", len(themes)*len(presets), corrected)
}

// TestAccentHueFollowsCorrectedAccent covers the path where ensureContrast
// rewrites the preset before it reaches the tokens.
func TestAccentHueFollowsCorrectedAccent(t *testing.T) {
	background := s.Hex("#ffffff")
	corrected := ensureContrast(s.Hex("#fbbf24"), background, 3)
	if corrected == s.Hex("#fbbf24") {
		t.Fatal("the sample color was not contrast-corrected")
	}
	base := s.Hex("#0b16211a")
	hue := accentedHue(corrected, base)
	if hue.R != corrected.R || hue.G != corrected.G || hue.B != corrected.B {
		t.Fatalf("hue %v does not follow the corrected accent %v", hue, corrected)
	}
	if hue.A != base.A {
		t.Fatalf("alpha drifted to %#x, want %#x", hue.A, base.A)
	}
}

// The native theme carries the base colors only, so the muted tones a shared
// control needs are resolved from the catalog by the semantic roles the
// theme exposes. A theme outside the catalog keeps the base colors.
func TestSemanticTonesResolveTheThemesMutedRoles(t *testing.T) {
	for _, variant := range Themes() {
		plain := Palette(variant.ID, variant.Appearance == "dark")
		tones := SemanticTonesFor(plain.UI())
		if tones.Danger != plain.Danger || tones.Warning != plain.Warning || tones.Success != plain.Success {
			t.Fatalf("%s: base colors drifted: %+v", variant.ID, tones)
		}
		if tones.DangerMuted != plain.DangerMuted || tones.WarningMuted != plain.WarningMuted ||
			tones.SuccessMuted != plain.SuccessMuted {
			t.Fatalf("%s: muted roles %v/%v/%v, want the theme roles %v/%v/%v", variant.ID,
				tones.DangerMuted, tones.WarningMuted, tones.SuccessMuted,
				plain.DangerMuted, plain.WarningMuted, plain.SuccessMuted)
		}
	}
	outside := ui.DarkTheme()
	tones := SemanticTonesFor(outside)
	if tones.DangerMuted != outside.Danger || tones.WarningMuted != outside.Warning || tones.SuccessMuted != outside.Success {
		t.Fatalf("a theme outside the catalog invented a muted tone: %+v", tones)
	}
}
