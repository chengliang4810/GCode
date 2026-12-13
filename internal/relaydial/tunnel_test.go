package relaydial

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/relay"
	"gcode/internal/remote"
)

const testHostID = "relaydialtest"

func TestTunnelBoundsHandshakeWithoutCallerDeadline(t *testing.T) {
	dial := StreamDialer(contracts.Target{}, nil, func(ctx context.Context) (*relay.Conn, error) {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > dialTimeout {
			t.Fatalf("relay and host handshakes have no shared timeout: %v", deadline)
		}
		return nil, context.Canceled
	})
	_, _ = dial(t.Context(), "tcp", "")
}

// relayFixture is one relay on the loopback interface plus the two device
// tokens a host and a client need. It is the smallest thing that behaves like
// the public relay: a host registers, a client opens one stream and gets a pipe.
type relayFixture struct {
	// wsURL is the relay's websocket base, what a person types before the '#'.
	wsURL string
	// hostID names the host inside the relay.
	hostID string

	identity remote.HostIdentity
	// clientToken is the read-scope device the client presents.
	clientToken string

	server *relay.Server
	http   *http.Server
	// devices is the table the relay and the host share in this fixture: a
	// pairing exchange through the tunnel writes to it, and the relay then
	// accepts the token the same process just issued.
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
	_, _, err = devices.Pair(bootstrap, "relay-dial-host")
	if err != nil {
		t.Fatalf("pair host: %v", err)
	}
	code, _, err := devices.IssueCode()
	if err != nil {
		t.Fatalf("issue client code: %v", err)
	}
	_, clientToken, err := devices.Pair(code, "relay-dial-client")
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
// given one connection must not be told there are no more while that connection
// is still being served.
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
// This is the shape cmd/gcode-server uses, reduced to what a test needs.
func serveHost(t *testing.T, fixture *relayFixture, handler http.Handler, certificate tls.Certificate) *relay.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	connection, err := relay.DialHost(ctx, fixture.wsURL, fixture.identity, fixture.devices.RelayGrants(), relay.DialOptions{})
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
			go func(stream net.Conn) {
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

// selfSigned makes a certificate for the given names and a pool that trusts it,
// which is what a test host behind the tunnel presents.
func selfSigned(t *testing.T, names ...string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: names[0]},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, name := range names {
		if address := net.ParseIP(name); address != nil {
			template.IPAddresses = append(template.IPAddresses, address)
			continue
		}
		template.DNSNames = append(template.DNSNames, name)
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}

// TestTunnelCarriesTheProtocolOverOneStream is the desktop half of the server's
// tunnel test: a relay address is parsed, one request runs on one relay stream,
// the host's TLS is verified inside it, and GET /v1/handshake comes back 200.
// Nothing on this side knows about the relay beyond the dialer.
func TestTunnelCarriesTheProtocolOverOneStream(t *testing.T) {
	fixture := newRelayFixture(t)
	certificate, roots := selfSigned(t, "127.0.0.1")
	requests := make(chan string, 8)
	handler := http.NewServeMux()
	handler.HandleFunc("GET /v1/handshake", func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Method + " " + r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"host":{"id":"` + testHostID + `"}}`))
	})
	handler.HandleFunc("GET /v1/devices", func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Method + " " + r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"devices":[]}`))
	})
	serveHost(t, fixture, handler, certificate)

	target, err := contracts.ParseTarget(fixture.wsURL + "#" + fixture.hostID)
	if err != nil {
		t.Fatalf("parse the relay address: %v", err)
	}
	if !target.Relay {
		t.Fatal("the relay address was not recognised")
	}
	dial := tunnelWithRoots(target, fixture.clientToken, roots)

	// The dialer finished the host's handshake, so its connection belongs on
	// DialTLSContext: DialContext would wrap it in a second handshake, which the
	// host would read as garbage on its plaintext side.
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

	// Then the real client, which is exactly what the desktop entry builds:
	// protocol version header, bearer token and typed JSON decoding all run on
	// connections the tunnel dialer opened.
	remoteClient, err := remote.NewClientVia(target.Origin, fixture.clientToken, dial)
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

// TestTunnelNamesACertificateMismatch is why the TLS name is carried separately
// from the relay's address: a certificate issued for another name is the one
// failure a person can fix, so the refusal has to say which name it saw.
func TestTunnelNamesACertificateMismatch(t *testing.T) {
	fixture := newRelayFixture(t)
	certificate, roots := selfSigned(t, "other.example")
	serveHost(t, fixture, http.NotFoundHandler(), certificate)

	target, err := contracts.ParseTarget(fixture.wsURL + "#" + fixture.hostID)
	if err != nil {
		t.Fatalf("parse the relay address: %v", err)
	}
	_, err = tunnelWithRoots(target, fixture.clientToken, roots)(context.Background(), "tcp", target.Origin)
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

// TestTunnelRejectsAnUntrustedCertificate keeps an interception from looking
// like a working connection: the host's certificate has to chain to a root.
func TestTunnelRejectsAnUntrustedCertificate(t *testing.T) {
	fixture := newRelayFixture(t)
	certificate, _ := selfSigned(t, "127.0.0.1")
	serveHost(t, fixture, http.NotFoundHandler(), certificate)
	target, err := contracts.ParseTarget(fixture.wsURL + "#" + fixture.hostID)
	if err != nil {
		t.Fatalf("parse the relay address: %v", err)
	}
	_, err = tunnelWithRoots(target, fixture.clientToken, x509.NewCertPool())(context.Background(), "tcp", target.Origin)
	if err == nil {
		t.Fatal("a certificate from an unknown authority was accepted")
	}
	if described := err.Error(); !strings.Contains(described, "not trusted") {
		t.Fatalf("an untrusted certificate was not named: %q", described)
	}
}

func TestTunnelVerifiesExplicitHostSPKIPin(t *testing.T) {
	fixture := newRelayFixture(t)
	certificate, _ := selfSigned(t, "desktop-host.example")
	serveHost(t, fixture, http.NotFoundHandler(), certificate)
	pin, err := remote.SelfSignedFingerprint(*certificate.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	address := fixture.wsURL + "#" + fixture.hostID + "@sha256="
	target, err := contracts.ParseTarget(address + strings.ToUpper(pin))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := Tunnel(target, fixture.clientToken)(context.Background(), "tcp", target.Origin)
	if err != nil {
		t.Fatalf("a matching pinned key must work without a trusted CA or relay-name SAN: %v", err)
	}
	_ = conn.Close()

	otherCertificate, _ := selfSigned(t, "desktop-host.example")
	target.HostSPKI, _ = remote.SelfSignedFingerprint(*otherCertificate.Leaf)
	if _, err := Tunnel(target, fixture.clientToken)(context.Background(), "tcp", target.Origin); err == nil ||
		!strings.Contains(err.Error(), "does not match the configured fingerprint") {
		t.Fatalf("unexpected result for a mismatched pin: %v", err)
	}
	if _, err := contracts.ParseTarget(address + pin[:16]); err == nil {
		t.Fatal("a shortened pin was accepted")
	}
}

// TestTunnelExplainsTheRelaysRefusals tells the two common deployment mistakes
// apart from a network failure: the host is not registered, and the address
// names a different host id.
func TestTunnelExplainsTheRelaysRefusals(t *testing.T) {
	t.Run("host offline", func(t *testing.T) {
		fixture := newRelayFixture(t)
		target, err := contracts.ParseTarget(fixture.wsURL + "#" + fixture.hostID)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		_, err = Tunnel(target, fixture.clientToken)(context.Background(), "tcp", target.Origin)
		if err == nil {
			t.Fatal("a connection to an absent host succeeded")
		}
		if got := err.Error(); !strings.Contains(got, "not connected to the relay") {
			t.Fatalf("the refusal did not say the host is offline: %q", got)
		}
	})
	t.Run("unknown host id", func(t *testing.T) {
		fixture := newRelayFixture(t)
		certificate, _ := selfSigned(t, "127.0.0.1")
		serveHost(t, fixture, http.NotFoundHandler(), certificate)
		target, err := contracts.ParseTarget(fixture.wsURL + "#somebodyelse")
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		_, err = Tunnel(target, fixture.clientToken)(context.Background(), "tcp", target.Origin)
		if err == nil {
			t.Fatal("a connection to an unknown host id succeeded")
		}
		if got := err.Error(); !strings.Contains(got, "host id") {
			t.Fatalf("the refusal did not name the host id: %q", got)
		}
	})
	t.Run("unknown token", func(t *testing.T) {
		fixture := newRelayFixture(t)
		certificate, _ := selfSigned(t, "127.0.0.1")
		serveHost(t, fixture, http.NotFoundHandler(), certificate)
		target, err := contracts.ParseTarget(fixture.wsURL + "#" + fixture.hostID)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		_, err = Tunnel(target, "not-a-real-token-value-000000")(context.Background(), "tcp", target.Origin)
		if err == nil {
			t.Fatal("the relay accepted an unknown token")
		}
		if got := err.Error(); !strings.Contains(got, "token") {
			t.Fatalf("the refusal did not mention the token: %q", got)
		}
	})
}

// TestPairTunnelRedeemsACodeThroughTheRelay 是"新设备首次配对"这一半的端到端
// 证据：设备手上没有任何令牌，经中继的配对流完成宿主的 TLS，把宿主签发的码
// 换成令牌；同一个中继进程随即认这个令牌，因为写进的是同一张设备表。
func TestPairTunnelRedeemsACodeThroughTheRelay(t *testing.T) {
	fixture := newRelayFixture(t)
	certificate, roots := selfSigned(t, "127.0.0.1")

	code, _, err := fixture.devices.IssueCode()
	if err != nil {
		t.Fatalf("issue a pairing code: %v", err)
	}
	var connection *relay.Conn
	handler := http.NewServeMux()
	handler.HandleFunc("POST /v1/pair", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Code       string `json:"code"`
			DeviceName string `json:"deviceName"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&request); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		device, token, err := fixture.devices.Pair(request.Code, request.DeviceName)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}
		if err := connection.SyncGrants(fixture.devices.RelayGrants()); err != nil {
			http.Error(w, "relay unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Device remote.Device `json:"device"`
			Token  string        `json:"token"`
		}{device, token})
	})
	connection = serveHost(t, fixture, handler, certificate)

	target, err := contracts.ParseTarget(fixture.wsURL + "#" + fixture.hostID)
	if err != nil {
		t.Fatalf("parse the relay address: %v", err)
	}
	client, err := remote.NewPairingClientVia(target.Origin, pairTunnelWithRoots(target, roots))
	if err != nil {
		t.Fatalf("build a pairing client on the tunnel: %v", err)
	}
	defer client.Close()
	device, err := client.Pair(context.Background(), code, "relay-dial-phone")
	if err != nil {
		t.Fatalf("pair through the relay: %v", err)
	}
	if device.ID == "" || device.Scope != remote.ScopeControl {
		t.Fatalf("paired device = %+v, want a control device", device)
	}
	token := client.DeviceToken()
	if _, err := fixture.devices.Authorize(token); err != nil {
		t.Fatalf("the relay does not accept the token pairing just issued: %v", err)
	}
	// 用新令牌开一条普通流：配对不是终点，它换来的凭据必须能立刻用。
	stream, err := tunnelWithRoots(target, token, roots)(context.Background(), "tcp", target.Origin)
	if err != nil {
		t.Fatalf("open a client stream with the new token: %v", err)
	}
	_ = stream.Close()
}
