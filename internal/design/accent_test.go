package design

import (
	"testing"

	s "github.com/egoist/mygo/style"
)

func TestAccentOverlayPreservesThemeOwnedRoles(t *testing.T) {
	for _, variant := range Themes() {
		for _, selection := range []string{"gcode", "orange", "amber", "green", "cyan", "blue", "pink"} {
			t.Run(variant.ID+"/"+selection, func(t *testing.T) {
				original := Palette(variant.ID, variant.Appearance == "dark")
				changed := ApplyAccent(original, selection)
				if contrast(changed.Accent, changed.Background) < 3 || contrast(changed.AccentOn, changed.AccentStrong) < 4.5 {
					t.Fatal("source contrast hardening failed")
				}
				if changed.ANSI != original.ANSI || changed.DiffAdd != original.DiffAdd || changed.DiffDelete != original.DiffDelete || changed.Success != original.Success {
					t.Fatal("accent recolored a theme-owned semantic role")
				}
				for key, color := range original.Syntax {
					if changed.Syntax[key] != color {
						t.Fatal("syntax changed")
					}
				}
			})
		}
	}
}

func TestOriginalAccentPresetPairs(t *testing.T) {
	if ApplyAccent(Palette("gcode-dark", true), "orange").Accent != s.Hex("#fb923c") {
		t.Fatal("wrong dark preset")
	}
	if ApplyAccent(Palette("gcode-light", false), "orange").Accent != s.Hex("#c2410c") {
		t.Fatal("wrong light preset")
	}
	original := Palette("dracula", true)
	if ApplyAccent(original, "theme").Accent != original.Accent {
		t.Fatal("theme default accent changed")
	}
}
