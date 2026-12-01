package main

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"

	"gcode/internal/i18n"
)

// startupLanguage is what the first frame is drawn in, from the two things MyGo
// reports: the language the app's user chose, which is empty while it follows
// the phone, and the language that resolves to. Both are BCP-47 tags, so they
// have to come out as one of the two catalogs the phone has.
func TestStartupLanguageIsAlwaysOneCatalog(t *testing.T) {
	for _, tc := range []struct{ chosen, shown, want string }{
		{"", "zh-Hans", i18n.Chinese}, // a phone set to Chinese: following it
		{"", "zh-CN", i18n.Chinese},
		{"", "en", i18n.English}, // a phone set to English, never chosen in the app
		{"", "en-US", i18n.English},
		{"en", "zh-Hans", i18n.English}, // a choice beats the phone
		{"zh-CN", "en", i18n.Chinese},
		{"", "", i18n.Chinese}, // nothing to go on: the host's own wording
	} {
		if got := startupLanguage(tc.chosen, tc.shown); got != tc.want {
			t.Errorf("startupLanguage(%q, %q) = %q, want %q", tc.chosen, tc.shown, got, tc.want)
		}
	}
}

// A phone whose reader never picked a language still shows one, and the Settings
// tab has to mark it. Before this the app kept the empty choice MyGo reports for
// "follow the phone", which equals neither catalog, so both names were drawn
// unmarked on a device whose text was Chinese — the report is
// docs/investigations/mobile-baocode-2026-12-01/after.md.
func TestSettingsMarksTheLanguageTheScreenIsIn(t *testing.T) {
	a := newApp()
	a.language = startupLanguage("", "zh-Hans")
	a.screen = screenSettings
	tt := build(t, a)

	chosen, ok := tt.AccessByRole(ui.RoleButton, "中文")
	if !ok {
		t.Fatalf("no 中文 choice: %v", tt.Texts())
	}
	other, ok := tt.AccessByRole(ui.RoleButton, "English")
	if !ok {
		t.Fatalf("no English choice: %v", tt.Texts())
	}

	chosenFace := buttonFace(t, tt, chosen.Bounds)
	otherFace := buttonFace(t, tt, other.Bounds)
	if chosenFace == otherFace {
		t.Fatalf("both language choices are drawn the same (%v): neither is marked", chosenFace)
	}
	// The marked one is the accent-filled face, which is the blue side of the
	// theme; the other keeps the surface with a hairline around it.
	if r, _, b, _ := chosenFace.RGBA(); b <= r {
		t.Fatalf("the chosen choice is %v, not the accent face", chosenFace)
	}
}

// buttonFace reads one pixel inside a button's left edge: on its centre line,
// where the corner radius no longer cuts in, and clear of its label, so what it
// samples is the face itself.
func buttonFace(t *testing.T, tt *ui.Tester, box ui.Rect) color.NRGBA {
	t.Helper()
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / 420
	x := int((box.X + 8) * scale)
	y := int((box.Y + box.H/2) * scale)
	r, g, b, a := img.At(x, y).RGBA()
	return color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: uint8(a >> 8)}
}
