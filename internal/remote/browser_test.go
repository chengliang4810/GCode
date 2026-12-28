package remote

import (
	"bytes"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/browser"
	"gcode/internal/hostauth"
)

func TestBrowserNetworkChangeCancelsParallelReads(t *testing.T) {
	f := newAuthzHost(t)
	started := make(chan struct{}, 2)
	done := make(chan error, 2)
	ctx, stop := context.WithTimeout(t.Context(), 4*time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		started <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-ctx.Done():
		}
		f.handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	defer stop()
	client, err := NewClient(server.URL, f.tokens[hostauth.Control])
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	go func() { _, err := client.BrowserFrame(ctx, "s", "tab", ""); done <- err }()
	go func() { _, err := client.BrowserTabs(ctx, "s"); done <- err }()
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("browser reads were serialized")
		}
	}
	client.NetworkChanged()
	for range 2 {
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("route change: %v", err)
			}
		case <-ctx.Done():
			t.Fatal("read continued on the old route")
		}
	}
}

func TestBrowserRequestBoundary(t *testing.T) {
	for _, raw := range []string{
		`{"action":"tabs","sessionId":""}`,
		`{"action":"tabs","sessionId":"   "}`,
		`{"action":"tabs","sessionId":"s","automated":true}`,
		`{"action":"tabs","sessionId":"s","tabId":"t"}`,
		`{"action":"frame","sessionId":"s"}`,
		`{"action":"frame","sessionId":"s","tabId":"t","previous":42}`,
		`{"action":"frame","sessionId":"s","tabId":"t","previous":null}`,
		`{"action":"tabs","sessionId":"s","previous":""}`,
		`{"action":"frame","sessionId":"s","tabId":"t","previous":"abc"}`,
		`{"action":"frame","sessionId":"s","tabId":"t","previous":"` + strings.Repeat("g", 64) + `"}`,
		`{"action":"frame","sessionId":"s","tabId":"t","previous":"` + strings.Repeat("b", 65) + `"}`,
		`{"action":"tabs","sessionId":"s","previous":"` + strings.Repeat("b", 64) + `"}`,
		`{"action":"ticket","sessionId":"s","tabId":"t","previous":"` + strings.Repeat("b", 64) + `"}`,
		`{"action":"select","sessionId":"s","tabId":"t","previous":"` + strings.Repeat("b", 64) + `"}`,
		`{"action":"open","sessionId":"s"}`,
		`{"action":"eval","sessionId":"s","tabId":"t"}`,
		`{"action":"input","sessionId":"s","tabId":"t","input":{"revision":1,"kind":"click","x":0,"y":0,"selector":""}}`,
		`{"action":"reload","sessionId":"s","sessionId":"z","tabId":"t"}`,
		`{"action":"back","sessionId":"s","tabId":"t","address":"http://localhost/"}`,
		`{"action":"close","sessionId":"s","tabId":"t","script":""}`,
		`{"action":"select","sessionId":"s","tabId":"t"}{}`,
	} {
		if a, err := decodeBrowserRequest(strings.NewReader(raw)); err == nil {
			if _, err := a.validate(); err == nil {
				t.Errorf("accepted %s", raw)
			}
		}
	}
	a, err := decodeBrowserRequest(strings.NewReader(`{"action":"frame","sessionId":"s","tabId":"t","previous":""}`))
	if err != nil || a.Previous != "" {
		t.Fatalf("empty previous on first frame: %v", err)
	}
	for _, address := range []string{"", "example.org", "//example.org", "http:", "https://:99", "https://localhost:70000", "http://user@localhost/", "file:///tmp/a", "data:text/plain,abc", "javascript:void(0)", "https://localhost/\nx"} {
		if browserAddress(address) {
			t.Errorf("accepted %q", address)
		}
	}
	for _, address := range []string{"http://[::1]:9080/", "https://localhost/页面?q=a%20b"} {
		if !browserAddress(address) {
			t.Errorf("rejected %q", address)
		}
	}
	for _, action := range []string{"back", "forward", "reload", "stop", "takeover", "release", "select", "close"} {
		if !browserNavigation(action) {
			t.Errorf("missing navigation %q", action)
		}
	}
}

func TestBrowserManualInput(t *testing.T) {
	for raw, want := range map[string]browser.Input{
		`{"revision":7,"kind":"click","x":0,"y":1}`:                          {Revision: 7, Kind: "click", Y: 1},
		`{"revision":7,"kind":"scroll","x":0.1,"y":0.5,"dx":-0.25,"dy":0.9}`: {Revision: 7, Kind: "scroll", X: 0.1, Y: 0.5, DX: -0.25, DY: 0.9},
		`{"revision":7,"kind":"type","text":" 测试🙂 "}`:                        {Revision: 7, Kind: "type", Text: " 测试🙂 "},
		`{"revision":7,"kind":"key","key":"ArrowDown"}`:                      {Revision: 7, Kind: "key", Key: "ArrowDown"},
	} {
		a := browserRequest{Action: "input", SessionID: "s", TabID: "t", Input: json.RawMessage(raw)}
		data, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		var received browserRequest
		if err := jsonv2.Unmarshal(data, &received, jsonv2.RejectUnknownMembers(true)); err != nil {
			t.Fatal(err)
		}
		got, err := received.validate()
		if err != nil || got != want {
			t.Fatalf("%s: %+v %v", raw, got, err)
		}
		if _, err := browser.InputScript(got); err != nil {
			t.Fatal(err)
		}
	}
	for _, raw := range []string{
		`null`, `{}`, `{"kind":"click","x":0,"y":1}`,
		`{"kind":"click","x":0,"y":1,"revision":0}`,
		`{"kind":"click","x":0,"y":1,"revision":-1}`,
		`{"kind":"click","x":0,"y":1,"revision":1.2}`,
		`{"kind":"click","x":0,"y":1,"revision":"1"}`,
		`{"kind":"click","x":0,"y":1,"revision":null}`,
		`{"kind":"click","x":0,"y":1,"revision":18446744073709551616}`,
		`{"kind":"click","x":0,"y":1,"revision":1,"revision":2}`,
		`{"revision":7,"kind":"click","x":0}`, `{"revision":7,"kind":"click","x":-0.001,"y":0.5}`,
		`{"revision":7,"kind":"click","x":1,"y":1.001}`, `{"revision":7,"kind":"click","x":null,"y":0}`,
		`{"revision":7,"kind":"click","x":0,"y":0,"dx":0}`, `{"revision":7,"kind":"scroll","x":0,"y":0,"dy":1e999}`,
		`{"revision":7,"kind":"scroll","x":0,"y":0,"dy":-101}`, `{"revision":7,"kind":"scroll","x":0,"y":0}`,
		`{"revision":7,"kind":"type","text":"a","pressEnter":false}`, `{"revision":7,"kind":"type","text":"a","selector":null}`,
		`{"revision":7,"kind":"type","text":"a","script":""}`, `{"revision":7,"kind":"type","text":"a","text":"b"}`,
		`{"revision":7,"kind":"type","text":"a","X":0}`, `{"revision":7,"kind":"type","text":"a"}{}`,
		`{"revision":7,"kind":"key","key":"Control+L"}`, `{"revision":7,"kind":"eval","text":"test"}`,
		`{"revision":7,"kind":"type","text":"` + strings.Repeat("a", (64<<10)+1) + `"}`,
	} {
		if _, err := decodeBrowserInput([]byte(raw)); err == nil {
			t.Errorf("accepted %.120s", raw)
		}
	}
}

func TestBrowserTicketConsumedOnce(t *testing.T) {
	tickets := browserTickets{pending: make(map[string]browserTicket)}
	target := browser.Target{SessionID: "s", TabID: "t"}
	id := tickets.issue("phone", target)
	if tickets.consume(id, "other", target) || tickets.consume(id, "phone", browser.Target{SessionID: "different", TabID: "t"}) ||
		tickets.consume(id, "phone", browser.Target{SessionID: "s", TabID: "different"}) {
		t.Fatal("ticket crossed devices or tabs")
	}
	var wg sync.WaitGroup
	var accepted atomic.Int32
	for range 16 {
		wg.Go(func() {
			if tickets.consume(id, "phone", target) {
				accepted.Add(1)
			}
		})
	}
	wg.Wait()
	if accepted.Load() != 1 {
		t.Fatalf("accepted %d copies", accepted.Load())
	}
	tickets.pending[id] = browserTicket{owner: "phone", target: target, expires: time.Now().Add(-time.Second)}
	if tickets.consume(id, "phone", target) {
		t.Fatal("expired ticket")
	}
}

func TestBrowserWriteLostResponseDoesNotReplay(t *testing.T) {
	var writes, issued atomic.Int32
	tickets := browserTickets{pending: make(map[string]browserTicket)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var a browserRequest
		if err := jsonv2.UnmarshalRead(r.Body, &a, jsonv2.RejectUnknownMembers(true)); err != nil {
			t.Error(err)
			return
		}
		in, err := a.validate()
		if err != nil {
			t.Error(err)
			return
		}
		target := browser.Target{SessionID: a.SessionID, TabID: a.TabID}
		if a.Action == "ticket" {
			issued.Add(1)
			writeJSON(w, tickets.issue("phone", target))
			return
		}
		if in.Revision != 9007199254740993 || !tickets.consume(a.Ticket, "phone", target) {
			t.Error("lost revision or invalid ticket")
			return
		}
		writes.Add(1)
		w.Header().Set("Content-Length", "512")
		_, _ = io.WriteString(w, `{"id":"tab","url":"https://example.test/private`)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, strings.Repeat("t", 32))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	data, err := client.BrowserInput(t.Context(), "s", "tab", `{"revision":9007199254740993,"kind":"key","key":"Enter"}`)
	if len(data) != 0 || !errors.Is(err, ErrBrowserOutcomeUnknown) || writes.Load() != 1 || issued.Load() != 1 {
		t.Fatalf("writes=%d tickets=%d outcome=%v", writes.Load(), issued.Load(), err)
	}
}

func TestBrowserErrorsHideTransportDetails(t *testing.T) {
	if err := browserRequestError(&responseError{status: http.StatusConflict, detail: browserPageChanged}, true); !strings.Contains(err.Error(), browserPageChanged) {
		t.Fatal("lost page change notice")
	}
	transport := &url.Error{Op: "POST", URL: "https://example.test/private", Err: context.Canceled}
	for _, tc := range []struct {
		err        error
		dispatched bool
		want       error
	}{
		{transport, false, context.Canceled},
		{transport, true, ErrBrowserOutcomeUnknown},
		{&responseError{status: 504, detail: "private"}, true, ErrBrowserOutcomeUnknown},
		{&responseError{status: 403, detail: "Authorization: private", cause: ErrScope}, true, ErrScope},
		{&responseError{status: 401, detail: "private", cause: ErrUnauthorized}, false, ErrUnauthorized},
	} {
		err := browserRequestError(tc.err, tc.dispatched)
		if !errors.Is(err, tc.want) || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "Authorization") {
			t.Fatal("incorrect or unsafe browser error")
		}
	}
}

func TestBrowserJPEG(t *testing.T) {
	for _, size := range []image.Point{{2400, 1200}, {900, 1800}, {370, 144}} {
		var data bytes.Buffer
		if err := png.Encode(&data, image.NewRGBA(image.Rectangle{Max: size})); err != nil {
			t.Fatal(err)
		}
		encoded, err := encodeBrowserFrame(t.Context(), data.Bytes(), "")
		if err != nil {
			t.Fatal(err)
		}
		got, err := jpeg.Decode(bytes.NewReader(encoded.Data))
		if err != nil {
			t.Fatal(err)
		}
		result := got.Bounds().Size()
		if max(result.X, result.Y) != min(1600, max(size.X, size.Y)) || size.X*result.Y != size.Y*result.X {
			t.Fatalf("%v -> %v", size, result)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := encodeBrowserFrame(ctx, nil, ""); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := encodeBrowserFrame(t.Context(), []byte("invalid"), ""); err == nil {
		t.Fatal("invalid PNG accepted")
	}
}

func TestBrowserScreenGrantAndHeadless(t *testing.T) {
	core := openTestHost(t)
	devices, phone := testPairedDevices(t, hostauth.Control)
	device, err := devices.Authorize(phone)
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Core: core, Devices: devices}
	blocked := openTestClient(t, core)
	if _, err := blocked.BrowserTabs(t.Context(), "s"); !errors.Is(err, ErrScope) {
		t.Fatalf("missing grant: %v", err)
	}
	var enabled atomic.Bool
	s.BrowserAllowed = func(id string) bool { return id == device.ID && enabled.Load() }
	h, err := s.Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(h)
	defer server.Close()
	client, err := NewClient(server.URL, phone)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.BrowserTabs(t.Context(), "s"); !errors.Is(err, ErrScope) {
		t.Fatalf("device without grant: %v", err)
	}
	enabled.Store(true)
	var failure *responseError
	if _, err = client.BrowserTabs(t.Context(), "s"); !errors.As(err, &failure) || failure.status != http.StatusNotImplemented {
		t.Fatalf("headless: %v", err)
	}
	enabled.Store(false)
	previous := strings.Repeat("a", 64)
	if _, err := client.BrowserFrame(t.Context(), "s", "t", previous); !errors.Is(err, ErrScope) {
		t.Fatalf("removed grant: %v", err)
	}
	if err := devices.Revoke(device.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := client.BrowserFrame(t.Context(), "s", "t", previous); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("revoked: %v", err)
	}
}
