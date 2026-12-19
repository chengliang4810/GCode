package desktop

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"testing"
	"time"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func importImages(t *testing.T, a *App, n int) []contracts.Attachment {
	t.Helper()
	var images []contracts.Attachment
	importer := a.service.(contracts.AttachmentImporter)
	for i := range n {
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 4+i, 4))); err != nil {
			t.Fatal(err)
		}
		items, err := importer.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{SessionID: a.state.Sessions[0].ID, Clipboard: &contracts.ClipboardAttachment{Name: fmt.Sprintf("image-%d.png", i), Data: encoded.Bytes()}})
		if err != nil || len(items) != 1 {
			t.Fatalf("image import %d: %v %+v", i, err, items)
		}
		images = append(images, items[0])
	}
	return images
}

func TestMediaPrefetchDoesNotDecodeUnopenedHistory(t *testing.T) {
	a := testApp(t)
	items := importImages(t, a, 3)
	hidden, shown, queued := items[0], items[1], items[2]
	snapshot := contracts.Snapshot{Attachments: []contracts.Attachment{hidden, shown, queued}}
	a.prefetchMedia(a.visibleMediaRefs(snapshot))
	if len(a.mediaSeen) != 0 {
		t.Fatalf("global attachment index caused reads: %v", a.mediaSeen)
	}
	snapshot.Messages = map[string][]contracts.Message{"selected": {{Blocks: []contracts.Block{{Attachment: &shown}}}}}
	snapshot.Queue = []contracts.QueuedMessage{{Attachments: []contracts.Attachment{queued}}}
	a.sessionID = "selected"
	a.prefetchMedia(a.visibleMediaRefs(snapshot))
	if len(a.mediaSeen) != 2 || !a.mediaSeen[shown.AssetRef] || !a.mediaSeen[queued.AssetRef] || hasMedia(hidden.AssetRef) {
		t.Fatalf("projected previews were not loaded: %v", a.mediaSeen)
	}
	if loadMedia(shown.AssetRef).bitmap == nil || loadMedia(queued.AssetRef).bitmap == nil {
		t.Fatal("projected images have no preview")
	}
	a.imageRef, a.imageOpen, a.imageZoom = shown.AssetRef, true, 1
	tt := ui.NewTester(a.View, 1320, 880)
	if err := tt.Click("Zoom in"); err != nil {
		t.Fatal(err)
	}
	if a.imageZoom != 1.25 {
		t.Fatal("image preview did not zoom")
	}
	if err := tt.Click("Reset zoom"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Close image"); err != nil {
		t.Fatal(err)
	}
}

func TestMediaPrefetchPromotesVisibleQueuedPreview(t *testing.T) {
	a := testApp(t)

	a.mediaActive = 4 // Keep all requests queued until a worker is free.
	items := importImages(t, a, 2)
	first, visible := items[0].AssetRef, items[1].AssetRef
	a.prefetchMedia([]string{first, visible})
	a.requestMedia(visible, true)
	a.requestMedia(visible, true)
	if q := a.mediaQueue; len(q) != 2 || q[0] != visible || q[1] != first {
		t.Fatalf("queued media = %v, want visible preview first without duplicates", q)
	}
}

func TestMediaPrefetchDoesNotRefillEvictedHistoryAndVisibleMissReloads(t *testing.T) {
	a := testApp(t)
	refs := attachmentMediaRefs(importImages(t, a, 17))
	a.prefetchMedia(refs)
	if len(a.mediaSeen) != 16 || a.mediaSeen[refs[0]] {
		t.Fatalf("preloaded %d images, want bounded trailing window", len(a.mediaSeen))
	}
	a.prefetchMedia(refs)
	if len(a.mediaSeen) != 16 || a.mediaSeen[refs[0]] {
		t.Fatal("unchanged snapshot reloaded historical images")
	}
	if a.attachmentMedia(refs[0]).bitmap == nil || !a.mediaSeen[refs[0]] {
		t.Fatal("scrolling back did not load an older preview")
	}
	mediaCacheMu.Lock()
	delete(mediaCache, refs[0])
	mediaCacheMu.Unlock()
	a.mediaAttempts[refs[0]] = time.Time{}
	if a.attachmentMedia(refs[0]).bitmap == nil || a.mediaAttempts[refs[0]].IsZero() {
		t.Fatal("visible cache eviction made old preview permanently unavailable")
	}
}
