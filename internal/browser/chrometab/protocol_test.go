package chrometab

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"gcode/internal/browser"
)

func TestReinviteWhileRunning(t *testing.T) {
	b := New(testID)
	defer b.Shutdown()
	first, old := bind(t, b, "one")
	second, other := bind(t, b, "two")
	firstDone := startRead(t.Context(), b, old, false)
	otherDone := startRead(t.Context(), b, other, true)
	action(t, first, message{ID: 1, Action: "read"})
	action(t, second, message{ID: 1, Action: "dom"})
	awaitError(t, startRead(t.Context(), b, old, true), browser.ErrUnavailable)

	next, current := bind(t, b, "one")
	if current.Grant <= old.Grant || current.Grant <= other.Grant {
		t.Fatal("grant generation did not increase")
	}
	disconnected(t, first)
	awaitError(t, firstDone, browser.ErrChromeAuthorization)
	if err := b.Close(t.Context(), old); err != browser.ErrChromeAuthorization {
		t.Fatal("old turn closed the new tab grant")
	}
	awaitError(t, startRead(t.Context(), b, old, true), browser.ErrChromeAuthorization)
	if _, err := b.Input(t.Context(), old, browser.Input{Kind: "click"}); err != browser.ErrChromeAuthorization {
		t.Fatal("old input targeted new tab")
	}
	if _, err := b.Open(t.Context(), old, testPage); err != browser.ErrChromeAuthorization {
		t.Fatal("old navigation targeted new tab")
	}
	if _, err := b.Navigate(t.Context(), old, browser.Back); err != browser.ErrChromeAuthorization {
		t.Fatal("old history request targeted new tab")
	}
	send(t, second, `{"type":"result","id":1,"text":"second"}`)
	awaitError(t, otherDone, nil)
	currentDone := startRead(t.Context(), b, current, false)
	action(t, next, message{ID: 1, Action: "read"})
	send(t, next, `{"type":"result","id":1,"text":"current"}`)
	awaitError(t, currentDone, nil)
}

func TestWaitingActionRevoked(t *testing.T) {
	for _, name := range []string{"release", "close", "shutdown", "disconnect", "cancel", "timeout"} {
		t.Run(name, func(t *testing.T) {
			b := New(testID)
			defer b.Shutdown()
			ws, target := bind(t, b, "one")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if name == "timeout" {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, 250*time.Millisecond)
				defer stop()
			}
			done := startRead(ctx, b, target, false)
			action(t, ws, message{ID: 1, Action: "read"})
			want := browser.ErrChromeAuthorization
			switch name {
			case "release":
				b.Release("one")
			case "close":
				if b.Close(t.Context(), target) != nil {
					t.Fatal("failed to revoke current tab")
				}
			case "shutdown":
				b.Shutdown()
			case "disconnect":
				ws.Close()
			case "cancel":
				cancel()
				want = context.Canceled
			case "timeout":
				want = context.DeadlineExceeded
			}
			awaitError(t, done, want)
			assertReleased(t, b, "one")
			if name != "disconnect" {
				disconnected(t, ws)
			}
		})
	}
}

func TestCancelAtReplyBoundary(t *testing.T) {
	b := New(testID)
	defer b.Shutdown()
	for i := range 12 {
		ws, target := bind(t, b, "one")
		ctx, cancel := context.WithCancel(t.Context())
		done := startRead(ctx, b, target, false)
		action(t, ws, message{ID: 1, Action: "read"})
		send(t, ws, `{"type":"result","id":1,"text":"first"}`)
		if i%2 == 0 {
			// A pong proves the reader accepted the preceding result.
			send(t, ws, `{"type":"ping"}`)
			if receive(t, ws) != `{"type":"pong"}` {
				cancel()
				t.Fatal("missing heartbeat after result")
			}
		}
		cancel()
		select {
		case err := <-done:
			if err == context.Canceled && i%2 == 1 {
				assertReleased(t, b, "one")
				continue
			}
			if err != nil {
				t.Fatal("completed action was canceled")
			}
		case <-time.After(testWait):
			t.Fatal("cancellation did not resolve")
		}
		next := startRead(t.Context(), b, target, true)
		action(t, ws, message{ID: 2, Action: "dom"})
		send(t, ws, `{"type":"result","id":2,"text":"second"}`)
		awaitError(t, next, nil)
	}
}

func TestCanceledBeforeDispatch(t *testing.T) {
	b := New(testID)
	defer b.Shutdown()
	ws, target := bind(t, b, "one")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	awaitError(t, startRead(ctx, b, target, false), context.Canceled)
	disconnected(t, ws)
	assertReleased(t, b, "one")
}

func TestExtensionErrors(t *testing.T) {
	b := New(testID)
	defer b.Shutdown()
	ws, target := bind(t, b, "one")
	for i, tc := range []struct {
		code string
		want error
	}{
		{"denied", browser.ErrChromeAuthorization},
		{"changed", browser.ErrPageChanged},
		{"unavailable", browser.ErrUnavailable},
	} {
		done := startRead(t.Context(), b, target, false)
		action(t, ws, message{ID: uint64(i + 1), Action: "read"})
		send(t, ws, `{"type":"result","id":`+strconv.Itoa(i+1)+`,"error":"`+tc.code+`"}`)
		awaitError(t, done, tc.want)
	}
}

func TestUnexpectedReplyEndsGrant(t *testing.T) {
	for _, tc := range []struct{ name, frame string }{
		{"wrong id", `{"type":"result","id":2}`},
		{"missing id", `{"type":"result","text":"unexpected"}`},
		{"extra response field", `{"type":"result","id":1,"url":"private"}`},
		{"unexpected error detail", `{"type":"result","id":1,"error":"private"}`},
		{"extra ping field", `{"type":"ping","id":0}`},
		{"extra handshake", `{"type":"hello"}`},
		{"invalid json", `{`},
		{"oversized", `{"type":"result","id":1,"text":"` + strings.Repeat("x", maxResultBytes) + `"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := New(testID)
			defer b.Shutdown()
			ws, target := bind(t, b, "one")
			done := startRead(t.Context(), b, target, false)
			action(t, ws, message{ID: 1, Action: "read"})
			send(t, ws, tc.frame)
			awaitError(t, done, browser.ErrChromeAuthorization)
			assertReleased(t, b, "one")
			disconnected(t, ws)
		})
	}
}

func TestUnexpectedPageContent(t *testing.T) {
	b := New(testID)
	defer b.Shutdown()
	ws, target := bind(t, b, "one")
	done := make(chan error, 1)
	go func() {
		_, err := b.Navigate(t.Context(), target, browser.Reload)
		done <- err
	}()
	action(t, ws, message{ID: 1, Action: "reload"})
	send(t, ws, `{"type":"result","id":1,"text":"unexpected"}`)
	awaitError(t, done, browser.ErrChromeAuthorization)
	disconnected(t, ws)
	assertReleased(t, b, "one")
}

func TestUnsolicitedResultAfterCompletion(t *testing.T) {
	b := New(testID)
	defer b.Shutdown()
	ws, target := bind(t, b, "one")
	done := startRead(t.Context(), b, target, false)
	action(t, ws, message{ID: 1, Action: "read"})
	send(t, ws, `{"type":"result","id":1,"text":"first"}`)
	awaitError(t, done, nil)
	send(t, ws, `{"type":"result","id":1,"text":"duplicate"}`)
	disconnected(t, ws)
	assertReleased(t, b, "one")
}
