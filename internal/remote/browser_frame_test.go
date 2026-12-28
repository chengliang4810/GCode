package remote

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/hostauth"
)

func TestBrowserFrameRoundTrip(t *testing.T) {
	pixels := image.NewRGBA(image.Rect(0, 0, 16, 16))
	var first, changed bytes.Buffer
	if err := png.Encode(&first, pixels); err != nil {
		t.Fatal(err)
	}
	pixels.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	if err := png.Encode(&changed, pixels); err != nil {
		t.Fatal(err)
	}
	firstTag := fmt.Sprintf("%x", sha256.Sum256(first.Bytes()))
	changedTag := fmt.Sprintf("%x", sha256.Sum256(changed.Bytes()))

	devices, token := testPairedDevices(t, hostauth.Control)
	device, err := devices.Authorize(token)
	if err != nil {
		t.Fatal(err)
	}
	var captures atomic.Int32
	s := Server{Devices: devices, BrowserAllowed: func(id string) bool { return id == device.ID }}
	mux := http.NewServeMux()
	mux.HandleFunc(browserRoute, func(w http.ResponseWriter, r *http.Request) {
		a, err := decodeBrowserRequest(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		if _, err := a.validate(); err != nil || a.Action != "frame" || a.SessionID != "s" || a.TabID != "t" {
			t.Errorf("invalid frame request: %+v, %v", a, err)
			return
		}
		source := first.Bytes()
		if captures.Add(1) >= 3 {
			source = changed.Bytes()
		}
		frame, err := encodeBrowserFrame(r.Context(), source, a.Previous)
		if err != nil {
			t.Error(err)
			return
		}
		s.writeBrowserResponse(w, requestDevice(r).ID, frame.Tag, frame.Data)
	})
	server := httptest.NewServer(s.authorize(mux))
	defer server.Close()
	client, err := NewClient(server.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for i, tc := range []struct {
		previous, tag string
		hasImage      bool
	}{
		{"", firstTag, true},
		{firstTag, firstTag, false},
		{firstTag, changedTag, true},
		{strings.ToUpper(changedTag), changedTag, false},
		{"", changedTag, true},
	} {
		frame, err := client.BrowserFrame(t.Context(), "s", "t", tc.previous)
		if err != nil || frame.Tag != tc.tag || (frame.Data != nil) != tc.hasImage || int(captures.Load()) != i+1 {
			t.Fatalf("frame %d: tag=%q bytes=%d requests=%d err=%v", i, frame.Tag, len(frame.Data), captures.Load(), err)
		}
		if tc.hasImage {
			if _, err := jpeg.Decode(bytes.NewReader(frame.Data)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestBrowserFrameInvalidResponse(t *testing.T) {
	var buf, large bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&large, image.NewRGBA(image.Rect(0, 0, 1601, 2)), nil); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	tag := strings.Repeat("a", 64)
	other := strings.Repeat("b", 64)
	for _, previous := range []string{"", tag} {
		var body []byte
		if previous == "" {
			body = data
		}
		frame, err := decodeBrowserFrame(previous, []string{strings.ToUpper(tag)}, body)
		if err != nil || frame.Tag != tag || !bytes.Equal(frame.Data, body) {
			t.Fatalf("non-canonical tag %q, %v", frame.Tag, err)
		}
	}
	for _, tc := range []struct {
		name, previous string
		tags           []string
		body           []byte
	}{
		{"missing tag", "", nil, data},
		{"empty tag", "", []string{""}, nil},
		{"duplicate tag", "", []string{tag, tag}, data},
		{"bad hex", "", []string{strings.Repeat("z", 64)}, data},
		{"short tag", "", []string{tag[:63]}, data},
		{"empty initial", "", []string{tag}, nil},
		{"empty changed", tag, []string{other}, nil},
		{"repeated image", tag, []string{tag}, data},
		{"not jpeg", "", []string{tag}, []byte("invalid\xff\xd9")},
		{"oversize jpeg", "", []string{tag}, large.Bytes()},
		{"truncated jpeg", "", []string{tag}, data[:len(data)-2]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeBrowserFrame(tc.previous, tc.tags, tc.body)
			if !errors.Is(err, errBrowserResponse) || got.Tag != "" || got.Data != nil {
				t.Fatalf("tag=%q bytes=%d err=%v", got.Tag, len(got.Data), err)
			}
		})
	}
}

func TestBrowserFramePermissionBeforeWrite(t *testing.T) {
	tag := strings.Repeat("b", 64)
	s := Server{BrowserAllowed: func(string) bool { return false }}
	for _, body := range [][]byte{nil, []byte("private image")} {
		w := httptest.NewRecorder()
		s.writeBrowserResponse(w, "device", tag, body)
		if w.Code != http.StatusForbidden || w.Header().Get(browserFrameHeader) != "" || strings.Contains(w.Body.String(), "private image") {
			t.Fatalf("denied frame: status=%d header=%v", w.Code, w.Header())
		}
	}
}
