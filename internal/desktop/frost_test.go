package desktop

import (
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The composer pill is a frosted surface: with a window material under it,
// the pill keeps the reference's light tint over the glass, so the shell
// shows through; without one, it lies flat on the page.
func TestComposerPillFollowsTheFrost(t *testing.T) {
	a := testApp(t)
	a.state.Settings.Appearance.Mode = "dark"
	a.state.Settings.Appearance.Surface = "theme"
	tt := ui.NewTester(a.View, 1320, 880)
	tt.SetVibrancy(true)
	tt.Frame()
	box, ok := tt.Find("Message")
	if !ok {
		t.Fatal("composer missing")
	}
	sample := func() [3]uint32 {
		img := tt.Image()
		x, y := int(box.X+box.W/2), int(box.Y+4)
		r, g, b, _ := img.At(x, y).RGBA()
		return [3]uint32{r >> 8, g >> 8, b >> 8}
	}
	frosted := sample()
	tt.SetVibrancy(false)
	tt.Frame()
	opaque := sample()
	if frosted == opaque {
		t.Fatalf("the frosted pill paints like the opaque one: %v", frosted)
	}
	// Native backdrop blending varies by platform. The tint must darken
	// every channel without losing the cool neutral color of the panel.
	minDarkening := uint32(5)
	if runtime.GOOS == "darwin" {
		// The macOS workspace card blends to RGB(40, 40, 45) over the sidebar material.
		minDarkening = 2
	}
	for i, channel := range frosted {
		if channel+minDarkening > opaque[i] || channel+11 < opaque[i] {
			t.Fatalf("frosted pill=%v, want a tint over the glass (opaque %v)", frosted, opaque)
		}
	}
	if frosted[0] != frosted[1] || frosted[2] < frosted[0]+2 || frosted[2] > frosted[0]+5 {
		t.Fatalf("unexpected hue for frosted pill: %v", frosted)
	}
	// Without a material the input tint lies flat on the page.
	if opaque != [3]uint32{42, 42, 47} {
		t.Fatalf("opaque pill=%v, want the flattened input tint", opaque)
	}
	captureFrostEvidence(t, tt, "composer-opaque")
	tt.SetVibrancy(true)
	tt.Frame()
	captureFrostEvidence(t, tt, "composer-frosted")
}

// captureFrostEvidence writes the frame under GCODE_FROST_EVIDENCE, the
// desktop audit convention (see layout_test.go).
func captureFrostEvidence(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("GCODE_FROST_EVIDENCE")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	encodeErr := png.Encode(file, tt.Image())
	closeErr := file.Close()
	if encodeErr != nil {
		t.Fatal(encodeErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}
