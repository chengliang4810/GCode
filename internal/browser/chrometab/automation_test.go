package chrometab

import (
	"context"
	"encoding/json/v2"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"gcode/internal/browser"

	"golang.org/x/net/websocket"
)

func action(t *testing.T, ws *websocket.Conn, want message) {
	t.Helper()
	want.Type = "action"
	var got message
	data := receive(t, ws)
	if strings.Contains(data, `"revision"`) ||
		json.Unmarshal([]byte(data), &got, json.RejectUnknownMembers(true)) != nil ||
		!reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected payload for %s action %d", want.Action, want.ID)
	}
}

func startRead(ctx context.Context, b *Bridge, target browser.Target, dom bool) <-chan error {
	done := make(chan error, 1)
	go func() {
		_, err := b.Read(ctx, target, dom)
		done <- err
	}()
	return done
}

func awaitError(t *testing.T, done <-chan error, want error) {
	t.Helper()
	select {
	case err := <-done:
		if err != want {
			t.Fatal("unexpected action error")
		}
	case <-time.After(testWait):
		t.Fatal("action was not completed")
	}
}

func TestAutomation(t *testing.T) {
	b := New(testID)
	defer b.Shutdown()
	ws, target := bind(t, b, "one")
	ctx := t.Context()
	wantTab := browser.Tab{Title: "Local", Automated: true, Active: true, URL: testPage, Loading: true}
	address := testPage + "/page?view=1#test"
	inputs := []browser.Input{
		{Kind: "type", Selector: "#text", Text: "输入内容", PressEnter: true},
		{Kind: "key", Key: "Space"},
		{Kind: "click", X: 0.2, Y: 0.5},
		{Kind: "scroll", X: 0.5, Y: 0.4, DX: -0.2, DY: 1.5},
	}
	done := make(chan error, 1)
	go func() {
		for _, dom := range []bool{false, true} {
			text, err := b.Read(ctx, target, dom)
			if err != nil || text != "本机测试页" {
				done <- errors.New("read failed")
				return
			}
		}
		if tab, err := b.Open(ctx, target, address); err != nil || tab != wantTab {
			done <- errors.New("open failed")
			return
		}
		for _, op := range []browser.Navigation{browser.Back, browser.Forward, browser.Reload} {
			if tab, err := b.Navigate(ctx, target, op); err != nil || tab != wantTab {
				done <- errors.New("navigation failed")
				return
			}
		}
		for _, in := range inputs {
			in.Revision = 12
			r, err := b.Input(ctx, target, in)
			if err != nil || r.Tab != wantTab || r.Scrolled != (in.Kind == "scroll") {
				done <- errors.New("input failed")
				return
			}
		}
		done <- b.Close(ctx, target)
	}()
	for i, op := range []string{"read", "dom", "open", "back", "forward", "reload", "input", "input", "input", "input"} {
		m := message{ID: uint64(i + 1), Action: op}
		fields := `"title":"Local","loading":true`
		switch op {
		case "open":
			m.URL = address
		case "read", "dom":
			fields += `,"text":"本机测试页"`
		case "input":
			m.Input = &inputs[i-6]
			if m.Input.Kind == "scroll" {
				fields += `,"scrolled":true`
			}
		}
		action(t, ws, m)
		if i == 0 {
			send(t, ws, `{"type":"ping"}`)
			if receive(t, ws) != `{"type":"pong"}` {
				t.Fatal("no pong while an action was in flight")
			}
		}
		send(t, ws, `{"type":"result","id":`+strconv.Itoa(i+1)+`,`+fields+`}`)
	}
	awaitError(t, done, nil)
	disconnected(t, ws)
	assertReleased(t, b, "one")
}

func TestAutomationScope(t *testing.T) {
	b := New(testID)
	defer b.Shutdown()
	ws, target := bind(t, b, "one")
	_, other := bind(t, b, "two")
	ctx := t.Context()
	for _, invalid := range []browser.Target{
		{SessionID: "one", Automated: true},
		{SessionID: "one", Grant: target.Grant},
		{SessionID: "one", Automated: true, Grant: other.Grant},
		{SessionID: "two", Automated: true, Grant: target.Grant},
		{SessionID: "one", Automated: true, Grant: target.Grant, TabID: "different"},
		{Automated: true, Grant: target.Grant},
	} {
		if _, err := b.Read(ctx, invalid, false); err != browser.ErrChromeAuthorization ||
			b.Close(ctx, invalid) != browser.ErrChromeAuthorization {
			t.Fatal("invalid target gained access")
		}
	}
	for _, address := range []string{
		"http://127.0.0.1:8124", "https://127.0.0.1:8123", "http://localhost:8123",
		"http://127.0.0.1:8123@localhost/", "http://user@127.0.0.1:8123/",
		"/relative", "//127.0.0.1:8123/", testPage + "\\local", "file:///", "about:blank",
		testPage + "/a b", testPage + "/%", testPage + "/" + strings.Repeat("x", 8192),
	} {
		if tab, err := b.Open(ctx, target, address); err != browser.ErrChromeAuthorization || tab != (browser.Tab{}) {
			t.Fatal("invalid or cross-origin URL accepted")
		}
	}
	for _, in := range []browser.Input{{Kind: "eval"}, {Kind: "click", X: 2}, {Kind: "type", Text: strings.Repeat("x", 65537)}} {
		if _, err := b.Input(ctx, target, in); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
	for _, op := range []browser.Navigation{browser.TakeOver, browser.Release, browser.Stop, "open", "close"} {
		if _, err := b.Navigate(ctx, target, op); err != browser.ErrUnsupported {
			t.Fatal("unsupported navigation accepted")
		}
	}
	if _, err := b.Capture(ctx, target); err != browser.ErrUnsupported {
		t.Fatal("capture supported")
	}
	if _, err := b.Console(ctx, target); err != browser.ErrUnsupported {
		t.Fatal("console supported")
	}
	if _, err := b.Evaluate(ctx, target, "1"); err != browser.ErrUnsupported {
		t.Fatal("evaluation supported")
	}
	send(t, ws, `{"type":"ping"}`)
	if receive(t, ws) != `{"type":"pong"}` || b.Generation("two") != other.Grant {
		t.Fatal("rejected action changed a connection")
	}
}

func TestPageOrigin(t *testing.T) {
	for _, tc := range []struct{ address, want string }{
		{"HTTP://LOCALHOST:80/index.html", "http://localhost"},
		{"https://localhost:443/?a=b", "https://localhost"},
		{"https://[::1]:8000/#page", "https://[::1]:8000"},
		{"http://127.0.0.1:", ""},
		{"http://127.0.0.1:65536", ""},
		{"http://127.0.0.1:0", ""},
		{"http://[invalid]", ""},
		{"http://[::1%25test]", ""},
		{"https://localhoſt", ""},
		{"https://İ", ""},
	} {
		if got := pageOrigin(tc.address); got != tc.want {
			t.Errorf("pageOrigin(%q) = %q, want %q", tc.address, got, tc.want)
		}
	}
}
