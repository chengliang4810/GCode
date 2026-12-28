package chrometab

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"gcode/internal/browser"

	"golang.org/x/net/websocket"
)

const (
	testID     = "abcdefghijklmnopabcdefghijklmnop"
	testOrigin = "chrome-extension://" + testID
	testPage   = "http://127.0.0.1:8123"
	testWait   = 3 * time.Second
)

func invite(t *testing.T, b *Bridge, session string) (address, token string) {
	t.Helper()
	code, err := b.Invite(session)
	parts := strings.Split(code, ":")
	if err != nil || len(parts) != 3 || parts[0] != "GCODE1" || len(parts[2]) != 43 {
		t.Fatal("invalid invitation")
	}
	port, err := strconv.ParseUint(parts[1], 10, 16)
	if err != nil || port == 0 {
		t.Fatal("invalid invitation port")
	}
	if raw, err := base64.RawURLEncoding.Strict().DecodeString(parts[2]); err != nil || len(raw) != 32 {
		t.Fatal("invalid invitation token format")
	}
	if origin, pending := b.Status(session); origin != "" || !pending || b.Generation(session) != 0 {
		t.Fatal("an invitation is not an active grant")
	}
	return "127.0.0.1:" + parts[1], parts[2]
}

func dial(t *testing.T, address string) *websocket.Conn {
	t.Helper()
	cfg, err := websocket.NewConfig("ws://"+address+"/v1/tab", testOrigin)
	if err != nil {
		t.Fatal("invalid local WebSocket address")
	}
	ctx, cancel := context.WithTimeout(t.Context(), testWait)
	defer cancel()
	ws, err := cfg.DialContext(ctx)
	if err != nil {
		t.Fatal("WebSocket upgrade failed")
	}
	t.Cleanup(func() { ws.Close() })
	if ws.SetDeadline(time.Now().Add(testWait)) != nil {
		t.Fatal("setting test socket deadline failed")
	}
	return ws
}

func send(t *testing.T, ws *websocket.Conn, text string) {
	t.Helper()
	if websocket.Message.Send(ws, text) != nil {
		t.Fatal("sending extension message failed")
	}
}

func receive(t *testing.T, ws *websocket.Conn) string {
	t.Helper()
	var data string
	if websocket.Message.Receive(ws, &data) != nil {
		t.Fatal("missing desktop message")
	}
	return data
}

func disconnected(t *testing.T, ws *websocket.Conn) {
	t.Helper()
	var frame string
	err := websocket.Message.Receive(ws, &frame)
	var netErr net.Error
	if err == nil || errors.As(err, &netErr) && netErr.Timeout() {
		t.Fatal("expected disconnection without an application message")
	}
}

func bind(t *testing.T, b *Bridge, session string) (*websocket.Conn, browser.Target) {
	t.Helper()
	addr, token := invite(t, b, session)
	ws := dial(t, addr)
	send(t, ws, `{"type":"hello","origin":"`+testPage+`","token":"`+token+`"}`)
	if receive(t, ws) != `{"type":"ready"}` {
		t.Fatal("unexpected ready message")
	}
	grant := b.Generation(session)
	if origin, pending := b.Status(session); origin != testPage || pending || grant == 0 {
		t.Fatal("missing tab grant")
	}
	return ws, browser.Target{SessionID: session, Automated: true, Grant: grant}
}

func assertReleased(t *testing.T, b *Bridge, session string) {
	t.Helper()
	if origin, pending := b.Status(session); origin != "" || pending || b.Generation(session) != 0 {
		t.Fatal("grant still available")
	}
}

func TestInviteLifecycle(t *testing.T) {
	for _, id := range []string{"", " ", testID + "/", strings.Repeat("z", 32)} {
		b := New(id)
		if code, err := b.Invite("one"); code != "" || err == nil {
			b.Shutdown()
			t.Fatal("invalid extension ID accepted")
		}
	}
	b := New(testID)
	defer b.Shutdown()
	for _, session := range []string{"", " \t"} {
		if code, err := b.Invite(session); code != "" || err == nil {
			t.Fatal("empty session accepted")
		}
	}
	oldAddr, oldToken := invite(t, b, "one")
	before := dial(t, oldAddr)
	addr, token := invite(t, b, "one")
	disconnected(t, before)
	if token == oldToken {
		t.Fatal("invitation was reused")
	}
	ws := dial(t, addr)
	send(t, ws, `{"type":"hello","origin":"`+testPage+`","token":"`+oldToken+`"}`)
	disconnected(t, ws)
	ws = dial(t, addr)
	send(t, ws, `{"type":"hello","origin":"`+testPage+`","token":"`+token+`"}`)
	if receive(t, ws) != `{"type":"ready"}` {
		t.Fatal("valid invitation was not accepted")
	}
	if c, err := net.DialTimeout("tcp4", addr, 300*time.Millisecond); err == nil {
		c.Close()
		t.Fatal("listener still accepts connections after pairing")
	}
	b.Release("one")
	disconnected(t, ws)
	assertReleased(t, b, "one")
	b.Release("one")
	addr, _ = invite(t, b, "two")
	unfinished := dial(t, addr)
	b.Shutdown()
	disconnected(t, unfinished)
	assertReleased(t, b, "two")
	if code, err := b.Invite("three"); err == nil || code != "" {
		t.Fatal("shutdown bridge generated an invitation")
	}
}

func TestExpiredInvite(t *testing.T) {
	b := New(testID)
	defer b.Shutdown()
	addr, token := invite(t, b, "one")
	ws := dial(t, addr)
	b.mu.Lock()
	s := b.sessions["one"]
	remaining := time.Until(s.expires)
	s.expires = time.Now().Add(-time.Second)
	b.mu.Unlock()
	if remaining > 120*time.Second || remaining < 115*time.Second {
		t.Fatal("wrong invitation lifetime")
	}
	// Even if the timer has not run yet, a late hello cannot activate a grant.
	send(t, ws, `{"type":"hello","origin":"`+testPage+`","token":"`+token+`"}`)
	disconnected(t, ws)
	assertReleased(t, b, "one")
	s.timer.Reset(0)
	select {
	case <-s.done:
	case <-time.After(testWait):
		t.Fatal("expired listener was not reclaimed")
	}
}

func TestUpgradeBoundary(t *testing.T) {
	b := New(testID)
	defer b.Shutdown()
	addr, _ := invite(t, b, "one")
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: testWait}
	defer client.CloseIdleConnections()
	for _, tc := range []struct {
		name, host, path string
		origins          []string
	}{
		{"missing origin", addr, "/v1/tab", nil},
		{"web page", addr, "/v1/tab", []string{testPage}},
		{"different extension", addr, "/v1/tab", []string{"chrome-extension://" + strings.Repeat("a", 32)}},
		{"trailing slash", addr, "/v1/tab", []string{testOrigin + "/"}},
		{"duplicate origin", addr, "/v1/tab", []string{testOrigin, testOrigin}},
		{"wrong host", "localhost" + strings.TrimPrefix(addr, "127.0.0.1"), "/v1/tab", []string{testOrigin}},
		{"missing port", "127.0.0.1", "/v1/tab", []string{testOrigin}},
		{"query", addr, "/v1/tab?unused=1", []string{testOrigin}},
		{"empty query", addr, "/v1/tab?", []string{testOrigin}},
		{"other path", addr, "/v1/tab/", []string{testOrigin}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := http.NewRequestWithContext(t.Context(), "GET", "http://"+addr+tc.path, nil)
			if err != nil {
				t.Fatal("invalid local request")
			}
			r.Host = tc.host
			r.Header.Set("Connection", "Upgrade")
			r.Header.Set("Upgrade", "websocket")
			r.Header.Set("Sec-WebSocket-Version", "13")
			r.Header.Set("Sec-WebSocket-Key", base64.StdEncoding.EncodeToString(make([]byte, 16)))
			r.Header["Origin"] = tc.origins
			resp, err := client.Do(r)
			if err != nil {
				t.Fatal("failed to test local upgrade")
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("unexpected status %d", resp.StatusCode)
			}
		})
	}
}

func TestInvalidHello(t *testing.T) {
	b := New(testID)
	defer b.Shutdown()
	addr, token := invite(t, b, "one")
	prefix := `{"type":"hello","token":"` + token + `",`
	for _, tc := range []struct{ name, data string }{
		{"ping first", `{"type":"ping"}`},
		{"missing token", `{"type":"hello","origin":"` + testPage + `"}`},
		{"other scheme", prefix + `"origin":"file:///" }`},
		{"includes path", prefix + `"origin":"` + testPage + `/page"}`},
		{"unknown field", prefix + `"origin":"` + testPage + `","tabId":1}`},
		{"duplicate field", prefix + `"origin":"","origin":"` + testPage + `"}`},
		{"multiple objects", prefix + `"origin":"` + testPage + `"}{}`},
		{"large frame", strings.Repeat(" ", maxHelloBytes) + prefix + `"origin":"` + testPage + `"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := dial(t, addr)
			send(t, ws, tc.data)
			disconnected(t, ws)
			if origin, pending := b.Status("one"); origin != "" || !pending {
				t.Fatal("invalid hello changed the invitation")
			}
		})
	}
	ws := dial(t, addr)
	if websocket.Message.Send(ws, []byte(prefix+`"origin":"`+testPage+`"}`)) != nil {
		t.Fatal("failed to send binary frame")
	}
	disconnected(t, ws)
}
