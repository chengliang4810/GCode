package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/storage"
)

func TestLoopbackPreviewTarget(t *testing.T) {
	for _, raw := range []string{"http://localhost:3000/a?q=1", "http://127.0.0.1:3000", "https://[::1]:3000"} {
		if _, port, err := loopbackPreviewTarget(raw); err != nil || port != 3000 {
			t.Errorf("%s: port=%d, err=%v", raw, port, err)
		}
	}
	for _, raw := range []string{"http://example.test:3000", "http://localhost.example.test:3000", "http://127.0.0.2:3000", "http://[::ffff:127.0.0.1]:3000", "http://localhost.:3000", "http://user@localhost:3000", "http://localhost:03000", "http://localhost:0", "//localhost:3000", "ftp://localhost:3000", "http://localhost:3000//example.test/"} {
		if _, _, err := loopbackPreviewTarget(raw); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, value := range []string{"*", "0", "3000-3010", "3000,", "65536"} {
		if _, err := previewPorts(value); err == nil {
			t.Errorf("accepted configuration %q", value)
		}
	}
}

func TestLoopbackPreviewPairedRoute(t *testing.T) {
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Forwarded-Host") != "" {
			t.Error("upstream received caller credentials, headers or method")
		}
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/text", http.StatusFound)
		case "/large":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, strings.Repeat("x", loopbackPreviewLimit+1))
		default:
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script>secret()</script><img src="/extra"><p>Example &amp; preview</p>`)
		}
	}))
	defer upstream.Close()
	_, port, err := net.SplitHostPort(upstream.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	hostStore, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := host.Open(host.Options{Storage: hostStore})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	devices := testDevices(t)
	token := testDeviceToken(t, devices, hostauth.Admin)
	backend := Server{Core: core, Devices: devices}
	call := func(allowlist, bearer, raw string, status int) string {
		t.Helper()
		backend.LoopbackPreviewPorts = allowlist
		handler, err := backend.Handler()
		if err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(loopbackPreviewRequest{URL: raw})
		r := httptest.NewRequest(http.MethodPost, loopbackPreviewPath, strings.NewReader(string(body)))
		r.Header.Set(ProtocolHeader, strconv.Itoa(ProtocolVersion))
		r.Header.Set("Authorization", "Bearer "+bearer)
		r.Header.Set("Cookie", "fixture=cookie")
		r.Header.Set("X-Forwarded-Host", "unused.example.test")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("status=%d, want %d: %s", w.Code, status, w.Body.String())
		}
		return w.Body.String()
	}
	call(port, "", upstream.URL, http.StatusUnauthorized)
	call("", token, upstream.URL, http.StatusForbidden)
	call(port, token, "http://example.test:"+port, http.StatusBadRequest)
	if got := requests.Load(); got != 0 {
		t.Fatalf("denied requests reached local service %d times", got)
	}
	body := call(port, token, "http://localhost:"+port+"/text", http.StatusOK)
	var result LoopbackPreview
	if json.Unmarshal([]byte(body), &result) != nil || result.Text != "Example & preview" {
		t.Fatalf("unexpected preview %s", body)
	}
	call(port, token, upstream.URL+"/redirect", http.StatusBadGateway)
	call(port, token, upstream.URL+"/large", http.StatusBadGateway)
	if got := requests.Load(); got != 3 {
		t.Fatalf("wanted one upstream hit per authorized request, got %d", got)
	}
	backend.LoopbackPreviewPorts = port
	handler, err := backend.Handler()
	if err != nil {
		t.Fatal(err)
	}
	pairedHost := httptest.NewServer(handler)
	defer pairedHost.Close()
	client, err := NewClient(pairedHost.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := client.PreviewLoopback(context.Background(), upstream.URL)
	if err != nil || preview.Text != result.Text {
		t.Fatalf("paired client preview = %+v, err=%v", preview, err)
	}
}
