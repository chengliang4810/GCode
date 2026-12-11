package desktop

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func encodePreviewGIF(t *testing.T, colors ...color.RGBA) []byte {
	t.Helper()
	clip := &gif.GIF{Config: image.Config{Width: 40, Height: 40}}
	for _, value := range colors {
		clip.Image = append(clip.Image, image.NewPaletted(image.Rect(0, 0, 40, 40), color.Palette{value}))
		clip.Delay = append(clip.Delay, 10)
	}
	var data bytes.Buffer
	if err := gif.EncodeAll(&data, clip); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestImagePreviewGIFPlayback(t *testing.T) {
	red, blue := color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			a := testApp(t, "default")
			a.palette = design.Palette("gcode-"+name, dark)
			a.state.Settings.Appearance.ReduceMotion = false
			a.state.Settings.Appearance.MotionPreference = "off"
			ref := "test://" + t.Name() + "/animated"
			cacheKeyboardTestImage(t, ref) // Registers cleanup for the shared media cache.
			storeMedia(ref, decodeMedia(encodePreviewGIF(t, red, blue), false))
			item := contracts.Attachment{Name: "animated.gif", AssetRef: ref, Width: 40, Height: 40}
			view := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				a.imageAttachment(item)
				a.imageDialog()
			}, 640, 480)
			button, ok := view.Find("Open animated.gif")
			if !ok {
				t.Fatal("GIF thumbnail is missing")
			}
			thumbnail := func() color.RGBA {
				return view.Image().RGBAAt(int(button.X+button.W/2), int(button.Y+button.H/2))
			}
			view.Advance(500 * time.Millisecond)
			if a.imageGIF != nil || thumbnail() != red {
				t.Fatal("the transcript thumbnail did not stay on the first frame")
			}
			if err := view.Click("Open animated.gif"); err != nil {
				t.Fatal(err)
			}
			pixel := func() color.RGBA { return view.Image().RGBAAt(320, 240) }
			if a.imageGIF == nil || a.imageGIF.player == nil || pixel() != red {
				t.Fatalf("GIF viewer did not open on the first frame: %v", pixel())
			}
			player := a.imageGIF.player
			waitForPreviewColor(t, view, pixel, blue)
			waitForPreviewColor(t, view, pixel, red)
			if err := view.Click("Zoom in"); err != nil || a.imageZoom != 1.25 || a.imageGIF.player != player {
				t.Fatalf("zoom did not preserve playback: zoom=%v err=%v", a.imageZoom, err)
			}
			view.Key(0, ui.KeyEscape)
			if a.imageOpen || a.imageGIF != nil || player.Playing() || thumbnail() != red {
				t.Fatal("closing the viewer did not release playback and restore the thumbnail")
			}
			if err := view.Click("Open animated.gif"); err != nil {
				t.Fatal(err)
			}
			if a.imageGIF == nil || a.imageGIF.player == player || pixel() != red {
				t.Fatal("reopening the GIF did not start a new playback on the first frame")
			}
			if err := view.Click("Close image"); err != nil {
				t.Fatal(err)
			}
			a.state.Settings.Appearance.ReduceMotion = true
			if err := view.Click("Open animated.gif"); err != nil {
				t.Fatal(err)
			}
			view.Advance(300 * time.Millisecond)
			if !a.imageOpen || a.imageGIF != nil || pixel() != red {
				t.Fatal("reduced motion did not use the static first frame")
			}
		})
	}
}

func waitForPreviewColor(t *testing.T, view *ui.Tester, pixel func() color.RGBA, want color.RGBA) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); pixel() != want; {
		if time.Now().After(deadline) {
			t.Fatalf("preview pixel = %v, want %v", pixel(), want)
		}
		time.Sleep(time.Millisecond)
		view.Advance(time.Millisecond)
	}
}

func TestImagePreviewGIFRejectsUnboundedOrIncompleteAnimation(t *testing.T) {
	red, blue := color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}
	animation := encodePreviewGIF(t, red, blue)
	large := bytes.Clone(animation)
	binary.LittleEndian.PutUint16(large[6:], 8000)
	binary.LittleEndian.PutUint16(large[8:], 8000)
	for name, data := range map[string][]byte{
		"oversize canvas": large,
		"single frame":    encodePreviewGIF(t, red),
		"missing trailer": animation[:len(animation)-1],
	} {
		t.Run(name, func(t *testing.T) {
			if player := decodePreviewGIF(data); player != nil {
				player.Close()
				t.Fatal("expected static fallback")
			}
		})
	}
}
