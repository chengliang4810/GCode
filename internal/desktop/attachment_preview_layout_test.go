package desktop

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func forgetTestMedia(t *testing.T, ref string) {
	t.Helper()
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

// A tall image keeps a small preview in the user's bubble, and the name and
// the words come under it: the attachment reads above what the user typed.
func TestMessageImagePreviewIsSmallAndAboveText(t *testing.T) {
	a := testApp(t, "default")
	ref := "test://tall-preview"
	storeMedia(ref, media{bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 393, 1144)))})
	forgetTestMedia(t, ref)
	item := contracts.Attachment{ID: "image-1", Name: "tall.png", MIME: "image/png", AssetRef: ref, Width: 393, Height: 1144}
	message := contracts.Message{ID: "m1", Role: "user", Blocks: []contracts.Block{
		{ID: "b1", Kind: "text", Text: "words after the picture"},
		{ID: "b2", Kind: "attachment", Attachment: &item},
	}}
	tt := ui.NewTester(func() { a.userMessageBubble(message) }, 720, 900)

	picture, ok := tt.Find("Open tall.png")
	if !ok || picture.W <= 0 || picture.H <= 0 {
		t.Fatalf("picture preview missing: %+v, found=%v", picture, ok)
	}
	if picture.W > imagePreviewMaxWidth || picture.H > imagePreviewMaxHeight {
		t.Fatalf("picture preview is %v×%v, over the %v×%v bound", picture.W, picture.H, imagePreviewMaxWidth, imagePreviewMaxHeight)
	}
	if picture.W >= picture.H {
		t.Fatalf("tall picture lost its aspect ratio: %v×%v", picture.W, picture.H)
	}
	name, ok := tt.Find("tall.png")
	if !ok {
		t.Fatal("attachment name missing")
	}
	text, ok := tt.Find("words after the picture")
	if !ok {
		t.Fatal("message text missing")
	}
	if !(picture.Y < name.Y && name.Y < text.Y) {
		t.Fatalf("attachment does not precede the text: picture=%+v name=%+v text=%+v", picture, name, text)
	}
}

// The composer chip draws the picture once its media lands, without the
// message list being rebuilt: reading mediaUpdates makes it update in place.
func TestComposerImageChipShowsPictureWhenMediaArrives(t *testing.T) {
	a := testApp(t, "default")
	ref := "test://pending-preview"
	forgetTestMedia(t, ref)
	item := contracts.Attachment{ID: "pending", Name: "later.png", MIME: "image/png", AssetRef: ref}
	tt := ui.NewTester(func() { a.attachmentChip(item, true) }, 320, 80)
	bounds, ok := tt.Find("Open later.png")
	if !ok {
		t.Fatal("chip has no picture button")
	}
	center := image.Point{X: int(bounds.X + bounds.W/2), Y: int(bounds.Y + bounds.H/2)}
	if pixel := tt.Image().RGBAAt(center.X, center.Y); pixel.R > 200 && pixel.G < 60 {
		t.Fatal("chip showed the picture before its media arrived")
	}

	storeMedia(ref, media{bitmap: redTestBitmap()})
	a.publishMediaUpdate()
	tt.Frame()
	bounds, ok = tt.Find("Open later.png")
	if !ok || bounds.W <= 0 || bounds.H <= 0 {
		t.Fatalf("chip picture button missing after load: %+v, found=%v", bounds, ok)
	}
	center = image.Point{X: int(bounds.X + bounds.W/2), Y: int(bounds.Y + bounds.H/2)}
	if pixel := tt.Image().RGBAAt(center.X, center.Y); !(pixel.R > 200 && pixel.G < 60) {
		t.Fatalf("chip did not draw the loaded picture in place: %v", pixel)
	}
}

func redTestBitmap() *ui.Bitmap {
	picture := image.NewRGBA(image.Rect(0, 0, 32, 24))
	draw.Draw(picture, picture.Bounds(), image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	return ui.NewBitmap(picture)
}

// A picture that recorded no size still gets a bounded preview: the media's
// own pixels must not size the element.
func TestImagePreviewWithoutRecordedSizeStaysBounded(t *testing.T) {
	for _, size := range [][2]float32{{0, 0}, {900, 3000}, {12, 8}} {
		w, h := imagePreviewSize(size[0], size[1])
		if w <= 0 || h <= 0 || w > imagePreviewMaxWidth || h > imagePreviewMaxHeight {
			t.Fatalf("preview of %v is %v×%v, over the %v×%v bound", size, w, h, imagePreviewMaxWidth, imagePreviewMaxHeight)
		}
	}
}
