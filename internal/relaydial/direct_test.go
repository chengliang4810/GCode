package relaydial

import (
	"crypto/sha256"
	"encoding/hex"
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

func TestRelayTargetRejectsSecondRoute(t *testing.T) {
	base := "wss://relay.example#desktop"
	pin := "@sha256=" + strings.Repeat("a", 64)
	if target, err := contracts.ParseTarget(base + pin); err != nil || !target.Relay || target.Raw != base+pin {
		t.Fatalf("relay target=%+v err=%v", target, err)
	}
	for _, hint := range []string{"192.168.1.8:27655", "[fd00::8]:27655", "8.8.8.8:443", "127.0.0.1:443", "foo:443", "10.1.2.3:0"} {
		for _, prefix := range []string{base, base + pin} {
			raw := prefix + "@lan=" + hint
			if _, err := contracts.ParseTarget(raw); err == nil {
				t.Errorf("accepted %q", raw)
			}
		}
	}
}
