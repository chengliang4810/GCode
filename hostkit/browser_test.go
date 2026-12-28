package hostkit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"gcode/internal/host"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

func TestBrowserClientBoundary(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := host.Open(host.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	devices, err := remote.OpenDevices(store.ConfigDirectory())
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	device, token, err := devices.Pair(code, "Browser test")
	if err != nil {
		t.Fatal(err)
	}
	handler, err := (remote.Server{Core: core, Devices: devices, BrowserAllowed: func(id string) bool { return id == device.ID }}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	rc, err := remote.NewClient(server.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	phone := &Client{client: rc, ctx: ctx, cancel: cancel}
	defer phone.Close()
	if _, err := phone.BrowserOpen("s", "", ""); err == nil {
		t.Fatal("empty URL")
	}
	if _, err := phone.BrowserNavigate("s", "tab", "input"); err == nil {
		t.Fatal("action confused with navigation")
	}
	if _, err := phone.BrowserInput("s", "tab", `{"kind":"type","revision":1,"selector":"input","text":"hello"}`); err == nil {
		t.Fatal("selector")
	}
	for _, raw := range []string{`{"kind":"key","key":"Tab"}`, `{"kind":"key","key":"Tab","revision":0}`} {
		if _, err := phone.BrowserInput("s", "tab", raw); err == nil {
			t.Fatal("missing or zero revision")
		}
	}
	if _, err := phone.BrowserTabs(""); err == nil {
		t.Fatal("empty session")
	}
	if _, err := phone.BrowserFrame("s", "", ""); err == nil {
		t.Fatal("missing tab")
	}
	if calls.Load() != 0 {
		t.Fatal("invalid arguments reached host")
	}
	if err := devices.Revoke(device.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := phone.BrowserInput("s", "tab", `{"kind":"click","revision":1,"x":0,"y":1}`); !errors.Is(err, remote.ErrUnauthorized) || calls.Load() != 1 {
		t.Fatalf("revoked input: %v, %d requests", err, calls.Load())
	}
	cancel()
	if _, err := phone.BrowserFrame("s", "tab", ""); !errors.Is(err, context.Canceled) || calls.Load() != 1 {
		t.Fatalf("canceled read: %v", err)
	}
}
