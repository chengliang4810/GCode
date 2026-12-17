package desktop

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"testing"
	"time"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

type mediaReadService struct {
	contracts.Service
	reads []string
	data  []byte
}

func (s *mediaReadService) ReadResource(_ context.Context, ref string) ([]byte, error) {
	s.reads = append(s.reads, ref)
	return s.data, nil
}

func TestMediaPrefetchDoesNotDecodeUnopenedHistory(t *testing.T) {
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	a := testApp(t, "default")
	service := &mediaReadService{Service: a.service, data: encoded.Bytes()}
	a.service = service
	prefix := "managed://" + t.TempDir()
	hidden := contracts.Attachment{MIME: "image/png", AssetRef: prefix + "/unopened-history"}
	shown := contracts.Attachment{MIME: "image/png", AssetRef: prefix + "/visible-history"}
	queued := contracts.Attachment{MIME: "image/png", AssetRef: prefix + "/queued-image"}
	snapshot := contracts.Snapshot{Attachments: []contracts.Attachment{hidden, shown, queued}}
	a.prefetchMedia(a.visibleMediaRefs(snapshot))
	if len(service.reads) != 0 {
		t.Fatalf("global attachment index caused reads: %v", service.reads)
	}
	snapshot.Messages = map[string][]contracts.Message{"selected": {{Blocks: []contracts.Block{{Attachment: &shown}}}}}
	snapshot.Queue = []contracts.QueuedMessage{{Attachments: []contracts.Attachment{queued}}}
	a.sessionID = "selected"
	a.prefetchMedia(a.visibleMediaRefs(snapshot))
	if len(service.reads) != 2 || service.reads[0] != shown.AssetRef || service.reads[1] != queued.AssetRef {
		t.Fatalf("projected previews were not loaded: %v", service.reads)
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
	a := testApp(t, "default")
	a.service = &mediaReadService{Service: a.service}
	a.mediaActive = 4 // Keep all requests queued until a worker is free.
	prefix := "managed://" + t.TempDir()
	first, visible := prefix+"/first", prefix+"/visible"
	a.prefetchMedia([]string{first, visible})
	a.requestMedia(visible, true)
	a.requestMedia(visible, true)
	if q := a.mediaQueue; len(q) != 2 || q[0] != visible || q[1] != first {
		t.Fatalf("queued media = %v, want visible preview first without duplicates", q)
	}
}

func TestMediaPrefetchDoesNotRefillEvictedHistoryAndVisibleMissReloads(t *testing.T) {
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	a := testApp(t, "default")
	service := &mediaReadService{Service: a.service, data: encoded.Bytes()}
	a.service = service
	refs := make([]string, 17)
	for i := range refs {
		refs[i] = fmt.Sprintf("managed://%s/%d", t.TempDir(), i)
	}
	a.prefetchMedia(refs)
	if len(service.reads) != 16 {
		t.Fatalf("preloaded %d images, want bounded trailing window", len(service.reads))
	}
	a.prefetchMedia(refs)
	if len(service.reads) != 16 {
		t.Fatal("unchanged snapshot reloaded historical images")
	}
	if a.attachmentMedia(refs[0]).bitmap == nil || len(service.reads) != 17 {
		t.Fatal("scrolling back did not load an older preview")
	}
	mediaCacheMu.Lock()
	delete(mediaCache, refs[0])
	mediaCacheMu.Unlock()
	a.mediaAttempts[refs[0]] = time.Time{}
	if a.attachmentMedia(refs[0]).bitmap == nil || len(service.reads) != 18 {
		t.Fatal("visible cache eviction made old preview permanently unavailable")
	}
}
