package relaydial

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/relay"
	"gcode/internal/storage"
	"gcode/internal/testenv/relaytest"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/remote"
)

func trustHost(target contracts.Target, roots *x509.CertPool) *tls.Config {
	config := hostTLSConfig(target)
	config.RootCAs = roots
	return config
}

func TestTunnelBoundsHandshakeWithoutCallerDeadline(t *testing.T) {
	host := relaytest.New(t)
	cert, _ := relaytest.Certificate(t, "127.0.0.1")
	host.Serve(t, http.NotFoundHandler(), cert, nil)
	target, err := contracts.ParseTarget(host.Address(t, cert))
	if err != nil {
		t.Fatal(err)
	}
	connect := clientConnection(target, host.Token)
	started := time.Now()
	dial := streamDialer(hostTLSConfig(target), func(ctx context.Context) (*relay.Conn, error) {
		// The relay upgrade has its own timeout. Inspect the tunnel's budget
		// before the upgrade, so that timeout cannot hide an unbounded dial.
		deadline, ok := ctx.Deadline()
		if !ok || deadline.Before(started.Add(dialTimeout)) || time.Until(deadline) > dialTimeout {
			t.Fatalf("unexpected tunnel deadline %v for dial started at %v", deadline, started)
		}
		return connect(ctx)
	})
	conn, err := dial(t.Context(), "tcp", target.Origin)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
}

func hostHandler(t *testing.T, r *relaytest.Host) http.Handler {
	t.Helper()
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := gcodehost.Open(gcodehost.Options{Storage: store})
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := core.Close(); err != nil {
			t.Error(err)
		}
	})
	handler, err := (remote.Server{Core: core, Screen: screenFixture{}, Devices: r.Devices, Meta: remote.HostMeta{ID: r.Identity.ID, Name: "Host"}, OnDevicesChanged: func(string) { r.SyncDevices() }}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func TestTunnelCarriesTheProtocolOverOneStream(t *testing.T) {
	fixture := relaytest.New(t)
	certificate, roots := relaytest.Certificate(t, "127.0.0.1")
	handler := hostHandler(t, fixture)
	fixture.Serve(t, handler, certificate, handler)

	target, err := contracts.ParseTarget(fixture.URL + "#" + fixture.Identity.ID)
	if err != nil {
		t.Fatalf("parse the relay address: %v", err)
	}
	if !target.Relay {
		t.Fatal("the relay address was not recognised")
	}
	dial := streamDialer(trustHost(target, roots), clientConnection(target, fixture.Token))

	transport := &http.Transport{DialTLSContext: dial, MaxIdleConnsPerHost: 1}
	client := &http.Client{Transport: transport, Timeout: 20 * time.Second}
	defer transport.CloseIdleConnections()
	response, err := client.Get(target.Origin + "/v1/handshake")
	if err != nil {
		t.Fatalf("GET /v1/handshake through the tunnel: %v", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/handshake = %d, want 200", response.StatusCode)
	}

	remoteClient, err := remote.NewClientVia(target.Origin, fixture.Token, dial)
	if err != nil {
		t.Fatalf("build the client on the tunnel: %v", err)
	}
	defer remoteClient.Close()
	identity, err := remoteClient.Identity(t.Context())
	if err != nil || identity.ID != fixture.Identity.ID {
		t.Fatalf("identity = %+v, err %v", identity, err)
	}
	devices, err := remoteClient.Devices(t.Context())
	if err != nil || len(devices) != 2 {
		t.Fatalf("devices %v, err %v", devices, err)
	}
	if stats := fixture.Relay.Hub().Stats(); stats.Hosts != 1 {
		t.Fatalf("relay hosts = %d, want the registered host", stats.Hosts)
	}
}

func TestTunnelNamesACertificateMismatch(t *testing.T) {
	fixture := relaytest.New(t)
	certificate, roots := relaytest.Certificate(t, "other.example")
	fixture.Serve(t, http.NotFoundHandler(), certificate, nil)

	target, err := contracts.ParseTarget(fixture.URL + "#" + fixture.Identity.ID)
	if err != nil {
		t.Fatalf("parse the relay address: %v", err)
	}
	_, err = streamDialer(trustHost(target, roots), clientConnection(target, fixture.Token))(context.Background(), "tcp", target.Origin)
	if err == nil {
		t.Fatal("a certificate for another name was accepted")
	}
	described := err.Error()
	for _, want := range []string{"does not match", target.ServerName, "other.example"} {
		if !strings.Contains(described, want) {
			t.Fatalf("the mismatch was not named: %q is missing from %q", want, described)
		}
	}
}

func TestTunnelRejectsAnUntrustedCertificate(t *testing.T) {
	fixture := relaytest.New(t)
	certificate, _ := relaytest.Certificate(t, "127.0.0.1")
	fixture.Serve(t, http.NotFoundHandler(), certificate, nil)
	target, err := contracts.ParseTarget(fixture.URL + "#" + fixture.Identity.ID)
	if err != nil {
		t.Fatalf("parse the relay address: %v", err)
	}
	_, err = streamDialer(trustHost(target, x509.NewCertPool()), clientConnection(target, fixture.Token))(context.Background(), "tcp", target.Origin)
	if err == nil {
		t.Fatal("a certificate from an unknown authority was accepted")
	}
	if described := err.Error(); !strings.Contains(described, "not trusted") {
		t.Fatalf("an untrusted certificate was not named: %q", described)
	}
}

func TestTunnelVerifiesExplicitHostSPKIPin(t *testing.T) {
	fixture := relaytest.New(t)
	certificate, _ := relaytest.Certificate(t, "desktop-host.example")
	fixture.Serve(t, http.NotFoundHandler(), certificate, nil)
	pin, err := hostauth.SelfSignedFingerprint(*certificate.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	address := fixture.URL + "#" + fixture.Identity.ID + "@sha256="
	target, err := contracts.ParseTarget(address + strings.ToUpper(pin))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := tunnel(target, fixture.Token)(context.Background(), "tcp", target.Origin)
	if err != nil {
		t.Fatalf("a matching pinned key must work without a trusted CA or relay-name SAN: %v", err)
	}
	_ = conn.Close()

	otherCertificate, _ := relaytest.Certificate(t, "desktop-host.example")
	target.HostSPKI, _ = hostauth.SelfSignedFingerprint(*otherCertificate.Leaf)
	if _, err := tunnel(target, fixture.Token)(context.Background(), "tcp", target.Origin); err == nil ||
		!strings.Contains(err.Error(), "does not match the configured fingerprint") {
		t.Fatalf("unexpected result for a mismatched pin: %v", err)
	}
	if _, err := contracts.ParseTarget(address + pin[:16]); err == nil {
		t.Fatal("a shortened pin was accepted")
	}
}

func TestTunnelExplainsTheRelaysRefusals(t *testing.T) {
	t.Run("host offline", func(t *testing.T) {
		fixture := relaytest.New(t)
		target, err := contracts.ParseTarget(fixture.URL + "#" + fixture.Identity.ID)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		_, err = tunnel(target, fixture.Token)(context.Background(), "tcp", target.Origin)
		if err == nil {
			t.Fatal("a connection to an absent host succeeded")
		}
		if got := err.Error(); !strings.Contains(got, "not connected to the relay") {
			t.Fatalf("the refusal did not say the host is offline: %q", got)
		}
	})
	t.Run("unknown host id", func(t *testing.T) {
		fixture := relaytest.New(t)
		certificate, _ := relaytest.Certificate(t, "127.0.0.1")
		fixture.Serve(t, http.NotFoundHandler(), certificate, nil)
		target, err := contracts.ParseTarget(fixture.URL + "#somebodyelse")
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		_, err = tunnel(target, fixture.Token)(context.Background(), "tcp", target.Origin)
		if err == nil {
			t.Fatal("a connection to an unknown host id succeeded")
		}
		if got := err.Error(); !strings.Contains(got, "host id") {
			t.Fatalf("the refusal did not name the host id: %q", got)
		}
	})
	t.Run("unknown token", func(t *testing.T) {
		fixture := relaytest.New(t)
		certificate, _ := relaytest.Certificate(t, "127.0.0.1")
		fixture.Serve(t, http.NotFoundHandler(), certificate, nil)
		target, err := contracts.ParseTarget(fixture.URL + "#" + fixture.Identity.ID)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		_, err = tunnel(target, "not-a-real-token-value-000000")(context.Background(), "tcp", target.Origin)
		if err == nil {
			t.Fatal("the relay accepted an unknown token")
		}
		if got := err.Error(); !strings.Contains(got, "token") {
			t.Fatalf("the refusal did not mention the token: %q", got)
		}
	})
}

func TestPairTunnelRedeemsACodeThroughTheRelay(t *testing.T) {
	fixture := relaytest.New(t)
	certificate, roots := relaytest.Certificate(t, "127.0.0.1")

	code, _, err := fixture.Devices.IssueCode()
	if err != nil {
		t.Fatalf("issue a pairing code: %v", err)
	}
	handler := hostHandler(t, fixture)
	fixture.Serve(t, handler, certificate, handler)
	target, err := contracts.ParseTarget(fixture.URL + "#" + fixture.Identity.ID)
	if err != nil {
		t.Fatalf("parse the relay address: %v", err)
	}
	paired, err := remote.Pair(t.Context(), target.Origin, streamDialer(trustHost(target, roots), pairConnection(target)), code, "relay-dial-phone")
	if err != nil {
		t.Fatal(err)
	}
	if paired.HostID != target.HostID || paired.HostName != "Host" {
		t.Fatal("pairing returned the wrong host")
	}
	device := paired.Device
	if device.ID == "" || device.Scope != hostauth.Control {
		t.Fatalf("paired device = %+v, want a control device", device)
	}
	token := paired.Token
	if _, err := fixture.Devices.Authorize(token); err != nil {
		t.Fatalf("the relay does not accept the token pairing just issued: %v", err)
	}
	stream, err := streamDialer(trustHost(target, roots), clientConnection(target, token))(context.Background(), "tcp", target.Origin)
	if err != nil {
		t.Fatalf("open a client stream with the new token: %v", err)
	}
	_ = stream.Close()
}

func TestTunnelRetriesWhenRelayIsReleasingAStream(t *testing.T) {
	server, err := relay.NewServer(relay.Options{Limits: relay.Limits{MaxStreamsPerDevice: 1}})
	if err != nil {
		t.Fatal(err)
	}
	next, err := server.Handler()
	if err != nil {
		t.Fatal(err)
	}
	var attempts atomic.Int32
	var first net.Conn
	var ready atomic.Bool
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ready.Load() || r.URL.Path != "/v1/relay/client" {
			next.ServeHTTP(w, r)
			return
		}
		attempt := attempts.Add(1)
		next.ServeHTTP(w, r)
		if attempt == 1 {
			_ = first.Close()
		}
	}))
	t.Cleanup(endpoint.Close)
	t.Cleanup(server.Hub().Close)
	host := relaytest.Register(t, "ws"+strings.TrimPrefix(endpoint.URL, "http"), "")
	code, _, err := host.Devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := host.Devices.Pair(code, "test client")
	if err != nil {
		t.Fatal(err)
	}
	certificate, _ := relaytest.Certificate(t, "127.0.0.1")
	host.Serve(t, http.NotFoundHandler(), certificate, nil)
	target, err := contracts.ParseTarget(host.Address(t, certificate))
	if err != nil {
		t.Fatal(err)
	}
	dial := tunnel(target, token)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	first, err = dial(ctx, "tcp", "")
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	ready.Store(true)
	retry, err := dial(ctx, "tcp", "")
	if err != nil {
		t.Fatal(err)
	}
	defer retry.Close()
	count := attempts.Load()
	if count < 2 || count > 4 {
		t.Fatalf("got %d relay requests for the retry", count)
	}
	if _, err := tunnel(target, "invalid-device-token-00000000000")(ctx, "tcp", ""); err == nil || !strings.Contains(err.Error(), "does not recognize") {
		t.Fatalf("unexpected token error %v", err)
	}
	if got := attempts.Load() - count; got != 1 {
		t.Fatalf("got %d requests for an invalid token", got)
	}
}

type screenFixture struct{}

func (screenFixture) HandleScreen(context.Context, remote.Device, remote.ScreenAction) ([]byte, error) {
	return bytes.Repeat([]byte("pixel"), 100000), nil
}
