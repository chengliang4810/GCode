package desktop

import (
	"image"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func cacheKeyboardTestImage(t *testing.T, ref string) {
	t.Helper()
	storeMedia(ref, media{bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 32, 24)))})
	t.Cleanup(func() {
		mediaCacheMu.Lock()
		defer mediaCacheMu.Unlock()
		delete(mediaCache, ref)
		for i, key := range mediaKeys {
			if key == ref {
				mediaKeys = append(mediaKeys[:i], mediaKeys[i+1:]...)
				break
			}
		}
	})
}

func TestImageAttachmentIsKeyboardAccessibleAndRestoresFocus(t *testing.T) {
	a := testApp(t, "default")
	ref := "test://keyboard-image"
	cacheKeyboardTestImage(t, ref)
	item := contracts.Attachment{Name: "keyboard.png", AssetRef: ref, Width: 32, Height: 24}
	tt := ui.NewTester(func(c *ui.Context) {
		a.imageAttachment(c, item)
		a.imageDialog(c)
	}, 720, 500)

	info, ok := tt.AccessByRole(ui.RoleButton, "Open keyboard.png")
	if !ok || !info.Focusable {
		t.Fatalf("image opener is not an accessible button: %+v, found=%v", info, ok)
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("Open keyboard.png") {
		t.Fatal("Tab did not focus the image opener")
	}
	tt.Key(0, ui.KeyEnter)
	if !a.imageOpen {
		t.Fatal("Enter did not open the image dialog")
	}
	if !tt.Focused("Zoom out") {
		t.Fatal("dialog did not move focus inside on open")
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("Reset zoom") {
		t.Fatal("Tab did not advance within the image dialog")
	}
	tt.Key(ui.Shift, ui.KeyTab)
	if !tt.Focused("Zoom out") {
		t.Fatal("Shift+Tab did not move backward within the image dialog")
	}
	tt.Key(0, ui.KeyEscape)
	if a.imageOpen || !tt.Focused("Open keyboard.png") {
		t.Fatalf("Escape did not close and restore focus: open=%v", a.imageOpen)
	}
	tt.Key(0, ui.KeySpace)
	if !a.imageOpen {
		t.Fatal("Space did not open the image dialog")
	}
	tt.Key(0, ui.KeyEscape)
	if a.imageOpen || !tt.Focused("Open keyboard.png") {
		t.Fatalf("Escape after Space did not close and restore focus: open=%v", a.imageOpen)
	}
}

func TestImageAttachmentFocusRingIsVisibleInBothThemes(t *testing.T) {
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{name: "light", dark: false},
		{name: "dark", dark: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t, "default")
			a.palette = design.Palette("rcode-"+tc.name, tc.dark)
			ref := "test://focus-ring-" + tc.name
			cacheKeyboardTestImage(t, ref)
			item := contracts.Attachment{Name: "focus.png", AssetRef: ref, Width: 32, Height: 24}
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(a.palette.UI())
				a.imageAttachment(c, item)
			}, 240, 120)
			beforeBounds, ok := tt.Find("Open focus.png")
			if !ok {
				t.Fatal("image opener bounds missing before focus")
			}
			before := append([]byte(nil), tt.Image().Pix...)
			tt.Key(0, ui.KeyTab)
			if !tt.Focused("Open focus.png") {
				t.Fatal("Tab did not focus the image opener")
			}
			afterBounds, ok := tt.Find("Open focus.png")
			if !ok || afterBounds != beforeBounds {
				t.Fatalf("focus ring changed image layout: before=%+v after=%+v found=%v", beforeBounds, afterBounds, ok)
			}
			after := tt.Image()
			changed, focusColored := 0, 0
			theme := a.palette.UI()
			for y := 0; y < after.Bounds().Dy(); y++ {
				for x := 0; x < after.Bounds().Dx(); x++ {
					index := (y*after.Bounds().Dx() + x) * 4
					if before[index] == after.Pix[index] && before[index+1] == after.Pix[index+1] && before[index+2] == after.Pix[index+2] && before[index+3] == after.Pix[index+3] {
						continue
					}
					changed++
					pixel := after.RGBAAt(x, y)
					if pixel.R == theme.Focus.R && pixel.G == theme.Focus.G && pixel.B == theme.Focus.B {
						focusColored++
					}
				}
			}
			if changed == 0 || focusColored == 0 {
				t.Fatalf("focused image opener did not render a theme focus ring: changed=%d focus-colored=%d", changed, focusColored)
			}
		})
	}
}
