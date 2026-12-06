package relay

import (
	"strings"
	"testing"
)

func TestDialClientRequiresTLSOutsideLoopback(t *testing.T) {
	for _, address := range []string{"ws://192.0.2.1", "ws://relay.example"} {
		t.Run(address, func(t *testing.T) {
			// No host ID is supplied, so even a regression cannot dial the network.
			conn, err := DialClient(t.Context(), address, "", "fixture", DialOptions{})
			if conn != nil || err == nil || !strings.Contains(err.Error(), "requires wss") {
				t.Fatalf("expected TLS validation before dialing, got %v", err)
			}
		})
	}
}
