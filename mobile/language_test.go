package main

import (
	"testing"
	"time"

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
//
// The mark is a green check at the row's right, not a second button face: the
// reference's settings page chooses in rows and says what is chosen with a mark,
// never by filling the row.
func TestSettingsMarksTheLanguageTheScreenIsIn(t *testing.T) {
	a := newApp()
	a.language = startupLanguage("", "zh-Hans")
	a.screen = screenSettings
	tt := build(t, a)
	if err := tt.Click(a.t("Language")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	tt.Advance(time.Second)

	chosen, ok := tt.AccessByRole(ui.RoleRadio, a.t("Follow system"))
	if !ok {
		t.Fatalf("no system language choice: %v", tt.Texts())
	}
	other, ok := tt.AccessByRole(ui.RoleRadio, "English")
	if !ok {
		t.Fatalf("no English choice: %v", tt.Texts())
	}
	if !chosen.Checked {
		t.Error("the language the screen is in is not marked as chosen")
	}
	if other.Checked {
		t.Error("both language choices are marked as chosen")
	}

	chosenGreen := greenInk(t, tt, chosen.Bounds)
	otherGreen := greenInk(t, tt, other.Bounds)
	if chosenGreen == 0 {
		t.Fatal("the chosen row draws no green mark")
	}
	if otherGreen != 0 {
		t.Fatalf("the unchosen row draws %d green pixels: the mark is not the choice", otherGreen)
	}
}

// greenInk counts the pixels of a row's right-hand end that carry the accent's
// green: the check that marks a chosen row, whatever color its label is. The
// window is 420 DIP wide in build, the width the row's boxes are laid out in.
func greenInk(t *testing.T, tt *ui.Tester, box ui.Rect) int {
	t.Helper()
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / 420
	x0, x1 := int((box.X+box.W-40)*scale), int((box.X+box.W)*scale)
	y0, y1 := int(box.Y*scale), int((box.Y+box.H)*scale)
	n := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			if g > r+20 && g > b+20 {
				n++
			}
		}
	}
	return n
}
