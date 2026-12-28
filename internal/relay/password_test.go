package relay

import (
	"context"
	"errors"
	"gcode/internal/hostauth"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRelayPasswordGatesEveryForwardingRoute(t *testing.T) {
	fixture := newFixture(t, Limits{})
	const password = "示例 password"
	server, err := NewServer(Options{Password: password})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := server.Handler()
	if err != nil {
		t.Fatal(err)
	}
	tlsServer := httptest.NewTLSServer(handler)
	defer tlsServer.Close()
	defer server.Hub().Close()
	base := "wss" + strings.TrimPrefix(tlsServer.URL, "https")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	opts := DialOptions{TLSConfig: tlsServer.Client().Transport.(*http.Transport).TLSClientConfig}
	check := func(role, token, password, want string) {
		t.Helper()
		opts.HostID = fixture.hostID
		opts.Password = password
		conn, err := dial(ctx, base, role, token, opts)
		if conn != nil {
			defer conn.Close()
		}
		if want == "" {
			if err != nil {
				t.Fatal(err)
			}
			return
		}
		var refusal *HandshakeError
		if !errors.As(err, &refusal) || refusal.Code != want {
			t.Fatalf("%s: got %v, want %s", role, err, want)
		}
	}
	for _, role := range []string{"host", "client", "pair"} {
		check(role, fixture.controlToken, "", CodeRelayPassword)
		check(role, fixture.controlToken, "wrong", CodeRelayPassword)
	}
	opts.Password = password
	host, err := DialHost(ctx, base, fixture.identity, fixture.devices.RelayGrants(fixture.identity.ID), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	for !server.Hub().HasHost(fixture.hostID) {
		select {
		case <-ctx.Done():
			t.Fatal("relay did not register the host")
		case <-time.After(time.Millisecond):
		}
	}
	check("client", "", password, CodeUnauthorized)
	check("client", fixture.controlToken, password, CodeUnauthorized)
	check("client", hostauth.RelayCredential(hostauth.TokenHash(fixture.controlToken), fixture.hostID), password, "")
	check("pair", "", password, "")
}

func TestRelayPasswordRejectsPlaintextBeforeDialing(t *testing.T) {
	_, err := DialPair(context.Background(), "ws://localhost", "host", DialOptions{Password: "secret"})
	if err == nil || err.Error() != "a relay password requires wss" {
		t.Fatalf("got %v", err)
	}
}
