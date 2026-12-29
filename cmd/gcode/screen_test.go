package main

import (
	"gcode/internal/remote"
	"testing"
	"time"
)

func TestScreenTrustedDeviceAndExclusiveSession(t *testing.T) {
	allowed := map[string]bool{"b": true}
	calls := 0
	screen := sharedScreen{allowed: allowed, apply: func(remote.ScreenAction) ([]byte, error) { calls++; return nil, nil }}
	request := func(id, action, token string, x float64) (string, bool) {
		b, err := screen.HandleScreen(t.Context(), remote.Device{ID: id}, remote.ScreenAction{Action: action, Session: token, X: x})
		return string(b), err == nil
	}
	reject := func(id, action, token string, x float64) {
		t.Helper()
		if _, ok := request(id, action, token, x); ok {
			t.Fatalf("accepted %s %s", id, action)
		}
	}
	reject("a", "frame", "", 0)
	reject("a", "open", "", 0)
	allowed["a"] = true
	session, ok := request("a", "open", "", 0)
	if !ok || session == "" {
		t.Fatal("missing grant")
	}
	reject("b", "click", session, 0)
	reject("a", "click", session, 2)
	reject("a", "frame", "invalid", 0)
	reject("b", "open", "", 0)
	if _, ok = request("a", "frame", session, 0); !ok || calls != 1 {
		t.Fatal("frame denied")
	}
	screen.last = time.Now().Add(-time.Hour)
	if _, ok = request("a", "frame", session, 0); !ok {
		t.Fatal("trusted viewer expired")
	}
	old := session
	session, ok = request("a", "open", "", 0)
	if !ok || old == session {
		t.Fatal("reconnection did not rotate grant")
	}
	reject("a", "frame", old, 0)
	delete(allowed, "a")
	reject("a", "frame", session, 0)
	allowed["a"] = true
	request("a", "close", session, 0)
	reject("a", "frame", session, 0)
	if calls != 2 {
		t.Fatal("unauthorized action reached native desktop")
	}
}

func TestScreenRevokeReleasesDragAndInvalidatesGrant(t *testing.T) {
	var actions []string
	screen := sharedScreen{allowed: map[string]bool{"phone": true}, apply: func(a remote.ScreenAction) ([]byte, error) {
		actions = append(actions, a.Action)
		return nil, nil
	}}
	device := remote.Device{ID: "phone"}
	open, err := screen.HandleScreen(t.Context(), device, remote.ScreenAction{Action: "open"})
	if err != nil {
		t.Fatal(err)
	}
	send := func(action, value string) error {
		_, err := screen.HandleScreen(t.Context(), device, remote.ScreenAction{Action: action, Text: value, Session: string(open)})
		return err
	}
	for _, invalid := range []string{"-9", "9", "0", "not a number"} {
		if send("wheel", invalid) == nil {
			t.Fatalf("invalid wheel %s", invalid)
		}
	}
	if send("wheel", "-1") != nil || send("down", "") != nil || send("move", "") != nil {
		t.Fatal("input rejected")
	}
	screen.setAllowed(nil)
	screen.setAllowed(map[string]bool{"phone": true})
	if send("move", "") == nil || len(actions) != 4 || actions[3] != "up" || screen.dragTimer != nil {
		t.Fatal(actions)
	}
}
