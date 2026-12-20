package remote

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestClientViaOpensConnectionsThroughTheDialer pins the contract a tunnel
// depends on: with a dialer supplied, every connection comes from it, and it is
// asked for a TLS connection rather than a plain one, because the dialer has
// already run the host's handshake inside the tunnel.
func TestClientViaOpensConnectionsThroughTheDialer(t *testing.T) {
	var calls atomic.Int64
	refused := errors.New("the test dialer was called")
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		calls.Add(1)
		return nil, refused
	}
	client, err := NewClientVia("https://host.example", strings.Repeat("x", 24), dial)
	if err != nil {
		t.Fatalf("build the client: %v", err)
	}
	if _, err := client.Devices(context.Background()); !errors.Is(err, refused) {
		t.Fatalf("request error = %v, want the dialer's own refusal", err)
	}
	if calls.Load() == 0 {
		t.Fatal("the client did not use the supplied dialer")
	}
}

func TestTunnelClientQueuesRequestsBeforeExhaustingRelayStreams(t *testing.T) {
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-release
		_, _ = w.Write([]byte(`{"devices":[]}`))
	}))
	defer server.Close()
	defer close(release)
	var dials atomic.Int64
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		dials.Add(1)
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}
	client, err := NewClientVia(strings.Replace(server.URL, "http://", "https://", 1), strings.Repeat("x", 24), dial)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finished := make(chan struct{}, 3)
	for range 3 {
		go func() { _, _ = client.Devices(ctx); finished <- struct{}{} }()
	}
	for range 3 {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("three permitted connections did not open")
		}
	}
	queued, cancelQueued := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancelQueued()
	if _, err := client.Devices(queued); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("queued request did not honor cancellation: %v", err)
	}
	if got := dials.Load(); got != 3 {
		t.Fatalf("opened %d connections instead of queuing behind the three active streams", got)
	}
	cancel()
	for range 3 {
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Fatal("canceled request did not exit")
		}
	}
}

// TestClientViaStillValidatesItsArguments keeps the tunnelled constructors as
// strict as the plain ones: a tunnel does not make a bad address or a short
// token acceptable.
func TestClientViaStillValidatesItsArguments(t *testing.T) {
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		return nil, errors.New("must not be called")
	}
	if _, err := NewClientVia("host.example", strings.Repeat("x", 24), dial); err == nil {
		t.Fatal("an address without a scheme was accepted")
	}
	if _, err := NewClientVia("https://host.example", "short", dial); err == nil {
		t.Fatal("a short device token was accepted")
	}
	if _, err := Pair(t.Context(), "http://host.example", dial, "PAIRCODE", "phone"); err == nil {
		t.Fatal("a public plaintext address was accepted")
	}
}

// TestNewClientWithoutADialerKeepsTheSystemDialer guards the ordinary path: an
// added parameter must not turn into a broken default.
func TestNewClientWithoutADialerKeepsTheSystemDialer(t *testing.T) {
	client, err := NewClient("https://host.example", strings.Repeat("x", 24))
	if err != nil {
		t.Fatalf("build the client: %v", err)
	}
	transport, ok := client.http.Transport.(protocolTransport).next.(*http.Transport)
	if !ok {
		t.Fatalf("transport is %T, want the standard one", client.http.Transport.(protocolTransport).next)
	}
	if transport.DialTLSContext != nil {
		t.Fatal("a client without a dialer was given one")
	}
}
