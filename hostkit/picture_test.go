package hostkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/attachmentio"
	"gcode/internal/contracts"
	"gcode/internal/hostauth"
)

func TestAttachmentPictureNeedsManagedRasterWithBoundedDimensions(t *testing.T) {
	valid := contracts.Attachment{AssetRef: attachmentio.ManagedRef("home", "photo"), Name: "photo.png", MIME: "image/png", Width: 4000, Height: 8000}
	for _, mime := range []string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp"} {
		a := valid
		a.MIME = mime
		if pictureOf(&a) == nil {
			t.Errorf("supported image rejected: %s", mime)
		}
	}
	for _, change := range []func(*contracts.Attachment){
		func(a *contracts.Attachment) { a.AssetRef = "" },
		func(a *contracts.Attachment) { a.AssetRef = "https://example.invalid/photo.png" },
		func(a *contracts.Attachment) { a.LocalPath = "photo.png"; a.AssetRef = "file:///photo.png" },
		func(a *contracts.Attachment) { a.MIME = "image/svg+xml" },
		func(a *contracts.Attachment) { a.MIME = "text/html" },
		func(a *contracts.Attachment) { a.Height = 0 },
		func(a *contracts.Attachment) { a.Width = -1 },
		func(a *contracts.Attachment) { a.Width++ },
		func(a *contracts.Attachment) { a.Width = 1; a.Height = contracts.MaxAttachmentImageDimension + 1 },
	} {
		a := valid
		change(&a)
		if pictureOf(&a) != nil {
			t.Errorf("unexpected preview: %+v", a)
		}
	}
}

func TestAttachmentPictureLoadsOnlyOnDemand(t *testing.T) {
	var requests atomic.Int32
	core, phone := mobileHost(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/resources" {
				requests.Add(1)
			}
			next.ServeHTTP(w, r)
		})
	})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 23, 41))); err != nil {
		t.Fatal(err)
	}
	files, err := core.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{
		Clipboard: &contracts.ClipboardAttachment{Name: "布局.png", MIME: "image/png", Data: encoded.Bytes()},
	})
	if err != nil || len(files) != 1 {
		t.Fatalf("image import: count=%d err=%v", len(files), err)
	}
	picture := files[0]
	note := contracts.Attachment{Name: "说明.txt", MIME: "text/plain", AssetRef: "private-note", LocalPath: "private-directory"}
	state := contracts.Snapshot{Messages: map[string][]contracts.Message{
		"chat": {{ID: "question", SessionID: "chat", Role: "user", Blocks: []contracts.Block{
			{ID: "image", Kind: "attachment", Attachment: &picture},
			{ID: "file", Kind: "attachment", Attachment: &note},
		}}},
	}}
	for _, scope := range []hostauth.Scope{hostauth.Read, hostauth.Control, hostauth.Admin} {
		raw, _ := project(state, "chat", scope, false, false)
		var frame struct {
			Messages []struct {
				Role, Text string
				Picture    *struct {
					Ref           string
					Width, Height int
				}
			}
		}
		if err := json.Unmarshal([]byte(raw), &frame); err != nil || len(frame.Messages) != 2 {
			t.Fatalf("frame: %v %v", err, frame)
		}
		first, second := frame.Messages[0], frame.Messages[1]
		p := first.Picture
		if first.Role != "attachment" || first.Text != picture.Name || p == nil || p.Ref != picture.AssetRef || p.Width != 23 || p.Height != 41 {
			t.Fatalf("missing image for %s: %+v", scope, first)
		}
		if second.Text != note.Name || second.Picture != nil || strings.Contains(raw, "private-") {
			t.Fatal("exposed a non-image reference or local path")
		}
	}
	if requests.Load() != 0 {
		t.Fatal("listing pictures downloaded bytes")
	}
	data, err := phone.PrepareResource(picture.AssetRef).Load()
	if err != nil || !bytes.Equal(data, encoded.Bytes()) || requests.Load() != 1 {
		t.Fatalf("explicit image read: reads=%d error=%v", requests.Load(), err)
	}
}

func TestCancelPictureReadReleasesOnlyItsOwnRequest(t *testing.T) {
	var requests atomic.Int32
	started, stopped := make(chan struct{}), make(chan struct{})
	core, phone := mobileHost(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/resources" && requests.Add(1) == 1 {
				close(started)
				select {
				case <-r.Context().Done():
					close(stopped)
				case <-t.Context().Done():
				}
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 5, 2))); err != nil {
		t.Fatal(err)
	}
	files, err := core.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{
		Clipboard: &contracts.ClipboardAttachment{Name: "预览.png", MIME: "image/png", Data: encoded.Bytes()},
	})
	if err != nil || len(files) != 1 {
		t.Fatalf("image import: count=%d err=%v", len(files), err)
	}
	ref := files[0].AssetRef
	discarded := phone.PrepareResource(ref)
	discarded.Cancel()
	if _, err := discarded.Load(); !errors.Is(err, context.Canceled) || requests.Load() != 0 {
		t.Fatalf("cancel before load: %v, requests=%d", err, requests.Load())
	}
	first := phone.PrepareResource(ref)
	defer first.Cancel()
	done := make(chan error, 1)
	go func() {
		_, err := first.Load()
		done <- err
	}()
	deadline, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	select {
	case <-started:
	case <-deadline.Done():
		t.Fatal("read did not reach host")
	}
	next := phone.PrepareResource(ref)
	defer next.Cancel()
	first.Cancel()
	select {
	case <-stopped:
	case <-deadline.Done():
		t.Fatal("dismissed preview still holds a request")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("closed preview: %v", err)
		}
	case <-deadline.Done():
		t.Fatal("reader did not exit on cancellation")
	}
	data, err := next.Load()
	if err != nil || !bytes.Equal(data, encoded.Bytes()) || requests.Load() != 2 {
		t.Fatalf("independent image read: requests=%d error=%v", requests.Load(), err)
	}
}
