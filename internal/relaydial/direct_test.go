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
		transport := &http.Transport{DialTLSContext: Direct(target)}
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
