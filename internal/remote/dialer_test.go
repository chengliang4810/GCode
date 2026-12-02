package remote

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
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
	if _, err := NewPairingClientVia("http://host.example", dial); err == nil {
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
