package main

import (
	"context"
	"crypto/tls"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/relay"
	"gcode/internal/remote"
)

const relayTestHostID = "mobiletest"

// relayFixture is one relay process on the loopback interface plus the device
// tokens a host and a client use. It is the smallest thing that behaves like the
// public relay: a host registers, a client opens one stream and gets a pipe.
type relayFixture struct {
	// wsURL is the relay's websocket base, what the phone types before the '#'.
	wsURL string
	// hostID names the host inside the relay.
	hostID string

	identity remote.HostIdentity
	// clientToken is the read-scope device the phone presents.
	clientToken string
	dialOptions relay.DialOptions

	server *relay.Server
	http   *http.Server
	// devices is the same table the relay loaded: a host end of the tunnel that
	// authorizes the phone's token reads it exactly like the relay does.
	devices *remote.Devices
}

func newRelayFixture(t *testing.T) *relayFixture {
	t.Helper()
	directory := t.TempDir()
	identity, err := remote.EnsureHostIdentity(directory)
	if err != nil {
		t.Fatal(err)
	}
	devices, err := remote.OpenDevices(directory)
	if err != nil {
		t.Fatalf("open device table: %v", err)
	}
	bootstrap, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatalf("bootstrap code: %v", err)
	}
	_, _, err = devices.Pair(bootstrap, "mobile-test-host")
	if err != nil {
		t.Fatalf("pair host: %v", err)
	}
	code, _, err := devices.IssueCode()
	if err != nil {
		t.Fatalf("issue client code: %v", err)
	}
	_, clientToken, err := devices.Pair(code, "mobile-test-phone")
	if err != nil {
		t.Fatalf("pair client: %v", err)
	}
	server, err := relay.NewServer(relay.Options{

		Limits: relay.DefaultLimits(),
		Logger: log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("new relay server: %v", err)
	}
	handler, err := server.Handler()
	if err != nil {
		t.Fatalf("relay handler: %v", err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	httpServer := &http.Server{Handler: handler}
	go func() { _ = httpServer.Serve(listener) }()
	t.Cleanup(func() {
		server.Hub().Close()
		_ = httpServer.Close()
	})
	return &relayFixture{
		wsURL:       "ws://" + listener.Addr().String(),
		hostID:      identity.ID,
		identity:    identity,
		clientToken: clientToken,
		server:      server,
		http:        httpServer,
		devices:     devices,
	}
}

// oneShotListener hands http.Server exactly one connection, which is what a
// single relay stream is. It then blocks until it is closed, because a server
// that was given one connection must not be told there are no more while that
// connection is still being served.
type oneShotListener struct {
	mu    sync.Mutex
	conn  net.Conn
	taken bool
	done  chan struct{}
	once  sync.Once
}

func newOneShotListener(conn net.Conn) *oneShotListener {
	return &oneShotListener{conn: conn, done: make(chan struct{})}
}

func (l *oneShotListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	if !l.taken {
		l.taken = true
		conn := l.conn
		l.mu.Unlock()
		return conn, nil
	}
	l.mu.Unlock()
	<-l.done
	return nil, net.ErrClosed
}

func (l *oneShotListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *oneShotListener) Addr() net.Addr { return l.conn.LocalAddr() }

// serveHost is the host end of the tunnel: register with the relay, then wrap
// each accepted stream in the host's own TLS and hand it to a real http.Server.
// This is the shape the server command uses, reduced to what a test needs.
func serveHost(t *testing.T, fixture *relayFixture, handler http.Handler, certificate tls.Certificate) *relay.Conn {
	t.Helper()
	return serveHostWatchingStreams(t, fixture, handler, certificate, nil)
}

// serveHostWatchingStreams is serveHost with a look at every stream before TLS:
// a test that cares whether the relay marked a stream as the pairing one uses it.
func serveHostWatchingStreams(t *testing.T, fixture *relayFixture, handler http.Handler, certificate tls.Certificate, onStream func(relay.Stream)) *relay.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	connection, err := relay.DialHost(ctx, fixture.wsURL, fixture.identity, fixture.devices.RelayGrants(), fixture.dialOptions)
	if err != nil {
		t.Fatalf("register the host with the relay: %v", err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	go func() {
		for {
			stream, err := connection.AcceptStream()
			if err != nil {
				return
			}
			if onStream != nil {
				onStream(stream)
			}
			go func(stream relay.Stream) {
				defer stream.Close()
				secure := tls.Server(stream, &tls.Config{
					Certificates: []tls.Certificate{certificate},
					MinVersion:   tls.VersionTLS12,
					NextProtos:   []string{"http/1.1"},
				})
				listener := newOneShotListener(secure)
				server := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
				_ = server.Serve(listener)
				_ = listener.Close()
			}(stream)
		}
	}()
	return connection
}

// TestTunnelCarriesTheProtocolToTheHost is the end-to-end check of the client's
// relay path: the phone opens a relay stream, runs the host's TLS inside it, and
// the existing HTTP client speaks the protocol over the result. Nothing here
// knows about the relay beyond the dialer.
func TestTunnelCarriesTheProtocolToTheHost(t *testing.T) {
	fixture := newRelayFixture(t)
	certificate, _ := selfSigned(t, "127.0.0.1")

	requests := make(chan string, 8)
	handler := http.NewServeMux()
	handler.HandleFunc("GET /v1/handshake", func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Method + " " + r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"host":{"id":"` + relayTestHostID + `"}}`))
	})
	handler.HandleFunc("GET /v1/devices", func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Method + " " + r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"devices":[]}`))
	})
	serveHost(t, fixture, handler, certificate)

	target, err := parseTarget(fixture.address(t, certificate))
	if err != nil {
		t.Fatalf("parse the relay address: %v", err)
	}
	if !target.relay {
		t.Fatal("the relay address was not recognised")
	}

	// First the plain HTTP exchange the acceptance run records: GET
	// /v1/handshake has to come back 200 through the tunnel. The dialer already
	// ran the host's TLS, so it goes on DialTLSContext.
	transport := &http.Transport{DialTLSContext: tunnelDialer(target, fixture.clientToken), MaxIdleConnsPerHost: 1}
	client := &http.Client{Transport: transport, Timeout: 20 * time.Second}
	defer transport.CloseIdleConnections()
	response, err := client.Get(target.address + "/v1/handshake")
	if err != nil {
		t.Fatalf("GET /v1/handshake through the tunnel: %v", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/handshake = %d, want 200", response.StatusCode)
	}

	// Then the real client, so the protocol layer (version header, bearer token,
	// typed decoding) is exercised over the same tunnel rather than a bare GET.
	remoteClient, err := remote.NewClientVia(target.address, fixture.clientToken, tunnelDialer(target, fixture.clientToken))
	if err != nil {
		t.Fatalf("build the client on the tunnel: %v", err)
	}
	devices, err := remoteClient.Devices(context.Background())
	if err != nil {
		t.Fatalf("list devices through the tunnel: %v", err)
	}
	if len(devices) != 0 {
		t.Fatalf("devices = %v, want none", devices)
	}

	seen := map[string]bool{}
	timeout := time.After(10 * time.Second)
	for len(seen) < 2 {
		select {
		case path := <-requests:
			seen[path] = true
		case <-timeout:
			t.Fatalf("the host never saw both requests: %v", seen)
		}
	}
	if stats := fixture.server.Hub().Stats(); stats.Hosts != 1 {
		t.Fatalf("relay hosts = %d, want the registered host", stats.Hosts)
	}
}

// TestTunnelReportsAMissingHost tells the common deployment mistake apart from a
// network failure: the relay is reachable, the host is not registered.
func TestTunnelRetriesWhenRelayIsReleasingAStream(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"code":"too-many-streams"}}`)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"code":"unauthorized"}}`)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	target := hostTarget{relayURL: "ws" + strings.TrimPrefix(server.URL, "http"), hostID: relayTestHostID}
	_, err := tunnelDialer(target, "test-token")(ctx, "tcp", "unused")
	if err == nil || !strings.Contains(err.Error(), "does not recognize") || attempts.Load() != 2 {
		t.Fatalf("dial = %v after %d attempts, want one retry and then an authentication error", err, attempts.Load())
	}
}

func TestTunnelReportsAMissingHost(t *testing.T) {
	fixture := newRelayFixture(t)
	target, err := parseTarget(fixture.wsURL + "#" + fixture.hostID)
	if err != nil {
		t.Fatalf("parse the relay address: %v", err)
	}
	_, err = tunnelDialer(target, fixture.clientToken)(context.Background(), "tcp", target.address)
	if err == nil {
		t.Fatal("a connection to an absent host succeeded")
	}
	if got := err.Error(); !strings.Contains(got, "not connected to the relay") {
		t.Fatalf("the refusal did not say the host is offline: %q", got)
	}
}

// TestTunnelRefusesAnUnknownHostID names the other deployment mistake: the host
// is online but the address points at a different identity.
func TestTunnelRefusesAnUnknownHostID(t *testing.T) {
	fixture := newRelayFixture(t)
	certificate, _ := selfSigned(t, "127.0.0.1")
	serveHost(t, fixture, http.NotFoundHandler(), certificate)
	target, err := parseTarget(fixture.wsURL + "#somebodyelse")
	if err != nil {
		t.Fatalf("parse the relay address: %v", err)
	}
	_, err = tunnelDialer(target, fixture.clientToken)(context.Background(), "tcp", target.address)
	if err == nil {
		t.Fatal("a connection to an unknown host id succeeded")
	}
	if got := err.Error(); !strings.Contains(got, "host id") {
		t.Fatalf("the refusal did not name the host id: %q", got)
	}
}

// TestTunnelRefusesAnUnknownToken keeps a revoked or unpaired phone out.
func TestTunnelRefusesAnUnknownToken(t *testing.T) {
	fixture := newRelayFixture(t)
	certificate, _ := selfSigned(t, "127.0.0.1")
	serveHost(t, fixture, http.NotFoundHandler(), certificate)
	target, err := parseTarget(fixture.wsURL + "#" + fixture.hostID)
	if err != nil {
		t.Fatalf("parse the relay address: %v", err)
	}
	_, err = tunnelDialer(target, "not-a-real-token-value-000000")(context.Background(), "tcp", target.address)
	if err == nil {
		t.Fatal("the relay accepted an unknown token")
	}
	if got := err.Error(); !strings.Contains(got, "token") {
		t.Fatalf("the refusal did not mention the token: %q", got)
	}
}

func (f *relayFixture) address(t *testing.T, certificate tls.Certificate) string {
	t.Helper()
	pin, err := remote.SelfSignedFingerprint(*certificate.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	return f.wsURL + "#" + f.hostID + "@sha256=" + pin
}
