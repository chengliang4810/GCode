package relay

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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

func TestDialIPv6DefaultPort(t *testing.T) {
	// The dialer parses the address before observing cancellation. No listener
	// or access to the machine's default HTTP and HTTPS ports is needed.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, address := range []string{"ws://[::1]", "wss://[::1]", "wss://[::1]:27656"} {
		if _, err := DialPair(ctx, address, "loopback", DialOptions{}); !errors.Is(err, context.Canceled) {
			t.Errorf("dial %s: got %v, want a valid address and a canceled dial", address, err)
		}
	}
}

func TestDialTimeoutIncludesRelayTLS(t *testing.T) {
	// TCP connects, but the server never sends its TLS handshake.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, err = DialPair(ctx, "wss://"+listener.Addr().String(), "test", DialOptions{Timeout: 250 * time.Millisecond})
	if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Fatalf("TLS handshake was not bounded by DialOptions.Timeout: err=%v, caller=%v", err, ctx.Err())
	}
}

func TestDialCancellationInterruptsUpgrade(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	}))
	defer server.Close()
	defer close(release)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := DialPair(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), "test", DialOptions{})
		done <- err
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("upgrade request did not reach server: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("upgrade request did not reach server")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("upgrade after cancellation = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("upgrade kept waiting for a response after cancellation")
	}
}
