package relaydial

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestDirectDialPinsTheSelfSignedHost(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	digest := sha256.Sum256(server.Certificate().RawSubjectPublicKeyInfo)
	for _, test := range []struct {
		pin string
		ok  bool
	}{
		{pin: hex.EncodeToString(digest[:]), ok: true},
		{pin: strings.Repeat("0", 64)},
	} {
		target, err := contracts.ParseTarget(server.URL + "#sha256=" + test.pin)
		if err != nil {
			t.Fatal(err)
		}
		transport := &http.Transport{DialTLSContext: direct(target)}
		client := &http.Client{Transport: transport}
		response, err := client.Get(target.Origin)
		if response != nil {
			_ = response.Body.Close()
		}
		transport.CloseIdleConnections()
		if test.ok {
			if err != nil || response.StatusCode != http.StatusNoContent {
				t.Fatalf("trusted direct request failed: %v", err)
			}
		} else if err == nil {
			t.Fatal("direct request with a different fingerprint succeeded")
		}
	}
}

func TestLANBeforeRelay(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	digest := sha256.Sum256(server.Certificate().RawSubjectPublicKeyInfo)
	pin := hex.EncodeToString(digest[:])
	sentinel := errors.New("relay")
	for _, tc := range []struct {
		name, pin         string
		cancel, wantRelay bool
	}{
		{"pinned", pin, false, false}, {"wrong host", strings.Repeat("0", 64), false, true}, {"cancel", pin, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := contracts.Target{LANAddress: server.Listener.Addr().String(), HostSPKI: tc.pin, ServerName: "relay.example"}
			called := false
			dial := preferLAN(target, func(context.Context, string, string) (net.Conn, error) { called = true; return nil, sentinel })
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.cancel {
				cancel()
			}
			conn, err := dial(ctx, "tcp", "relay.example:443")
			if conn != nil {
				defer conn.Close()
			}
			if called != tc.wantRelay || tc.wantRelay && !errors.Is(err, sentinel) || tc.cancel && !errors.Is(err, context.Canceled) || !tc.wantRelay && !tc.cancel && (conn == nil || err != nil) {
				t.Fatalf("relay=%v conn=%v err=%v", called, conn != nil, err)
			}
		})
	}
}
func TestLANInvitation(t *testing.T) {
	base := "wss://relay.example#desktop@sha256=" + strings.Repeat("a", 64)
	for _, addr := range []string{"192.168.1.8:27655", "[fd00::8]:27655"} {
		raw := base + "@lan=" + addr
		target, err := contracts.ParseTarget(raw)
		if err != nil || target.Raw != raw || target.LANAddress != addr || target.HostID != "desktop" {
			t.Fatalf("target=%+v err=%v", target, err)
		}
	}
	for _, raw := range []string{base + "@lan=8.8.8.8:443", base + "@lan=127.0.0.1:443", base + "@lan=foo:443", base + "@lan=10.1.2.3:0", "wss://relay.example#desktop@lan=10.1.2.3:443"} {
		if _, err := contracts.ParseTarget(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}
