package remote

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/storage"
)

func TestSessionTreeRequiresReadAndControlScopes(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	core, err := gcodehost.Open(gcodehost.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	if err = core.CreateSession(ctx, contracts.CreateSession{Name: "Permissions"}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil || len(state.Sessions) != 1 {
		t.Fatal("create", err)
	}
	id := state.Sessions[0].ID
	devices, err := OpenDevices(store.ConfigDirectory())
	if err != nil {
		t.Fatal(err)
	}
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	t.Cleanup(host.Close)
	pair := func(scope hostauth.Scope) *Client {
		t.Helper()
		devices.mu.Lock()
		code, _, err := devices.issueLocked(devices.now(), scope, false)
		devices.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		dev, token, err := devices.Pair(code, "tree reader")
		if err != nil || dev.Scope != scope {
			t.Fatal("pairing", dev.Scope, err)
		}
		client, err := NewClient(host.URL, token)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = client.Close() })
		return client
	}
	read, control := pair(hostauth.Read), pair(hostauth.Control)
	view, err := read.SessionTree(ctx, id)
	if err != nil || view.SessionID != id || len(view.Nodes) > 0 {
		t.Fatal("read-only tree", err)
	}
	check := func(c *Client, method, path string, body any, want int) {
		t.Helper()
		req, err := c.newRequest(ctx, method, path, body)
		if err != nil {
			t.Fatal(err)
		}
		response, err := c.sendAcceptingStatus(req, want)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != want {
			t.Fatalf("%s %s: got %d, want %d", method, path, response.StatusCode, want)
		}
	}
	const route = "/v1/sessions/tree"
	check(read, http.MethodPut, route, map[string]string{"sessionId": id, "nodeId": "empty"}, http.StatusForbidden)
	check(read, http.MethodPost, route+"/fork", map[string]string{"sessionId": id, "nodeId": "empty", "requestId": "fork"}, http.StatusForbidden)
	check(read, http.MethodGet, route+"?sessionId="+id+"&sessionId=second", nil, http.StatusBadRequest)
	check(control, http.MethodPut, route, map[string]string{"sessionId": id, "nodeId": "empty", "unknown": "field"}, http.StatusBadRequest)
	check(control, http.MethodPost, route+"/fork", map[string]string{"sessionId": id, "nodeId": "empty", "requestId": "fork", "title": strings.Repeat("x", 65<<10)}, http.StatusBadRequest)
	after, err := core.Snapshot(ctx)
	if err != nil || len(after.Sessions) != 1 || after.Revision != state.Revision {
		t.Fatal("invalid request changed the host", err)
	}
}
