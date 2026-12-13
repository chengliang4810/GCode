// Package relaydial turns a relay address into the dialer a remote client uses.
//
// A host behind a relay is reached in two steps: open one websocket stream to
// the relay, then run the host's own TLS inside it. The relay only copies bytes,
// so the certificate the client checks is the host's own and the relay could
// not read the session even if it wanted to:
//
//	client ──wss──▶ relay ──wss──▶ host
//	          └─ stream ─▶ tls.Client ─▶ the host's plain HTTP/1.1
//
// Every request gets its own stream: one relay client connection is exactly one
// stream, so sharing one would block every other request behind it.
package relaydial

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/relay"
	"gcode/internal/remote"
)

// dialTimeout bounds both the relay websocket handshake and the host's TLS
// handshake inside the stream. A relay or host that takes longer than this is
// unreachable rather than slow.
const dialTimeout = 15 * time.Second

// Direct returns a TLS dialer for an explicitly pinned direct connection.
func Direct(target contracts.Target) remote.DialFunc {
	if target.HostSPKI == "" {
		return nil
	}
	dialer := tls.Dialer{
		NetDialer: &net.Dialer{Timeout: dialTimeout},
		Config:    HostTLSConfig(target, nil),
	}
	return dialer.DialContext
}

// Tunnel returns the dialer that reaches target through the relay it names.
// The caller keeps the remote client unchanged: the connection it receives
// already finished the host's handshake, which is why it belongs on
// http.Transport.DialTLSContext rather than DialContext.
func Tunnel(target contracts.Target, token string) remote.DialFunc {
	return tunnelWithRoots(target, token, nil)
}

// PairTunnel returns the dialer a device without a token uses to reach the
// host's pairing exchange through a relay. The relay accepts this connection
// unauthenticated on purpose: pairing is what creates the token every later
// connection presents.
//
// The tunnel inside is the same as Tunnel's - the host's own TLS, checked
// against the host's certificate - so the code travels encrypted and the relay
// still sees nothing. What differs is on the host end: the stream carries only
// POST /v1/pair and refuses everything else.
func PairTunnel(target contracts.Target) remote.DialFunc {
	return pairTunnelWithRoots(target, nil)
}

// tunnelWithRoots is Tunnel with an explicit trust store. The app always passes
// nil, which means the system roots; a test passes the pool that trusts the
// certificate it made itself.
func tunnelWithRoots(target contracts.Target, token string, roots *x509.CertPool) remote.DialFunc {
	return StreamDialer(target, roots, func(ctx context.Context) (*relay.Conn, error) {
		conn, err := relay.DialClient(ctx, target.RelayURL, target.HostID, token, relay.DialOptions{Timeout: dialTimeout, Password: target.RelayPassword})
		return conn, DescribeRefusal(err)
	})
}

// pairTunnelWithRoots is PairTunnel with an explicit trust store, for tests.
func pairTunnelWithRoots(target contracts.Target, roots *x509.CertPool) remote.DialFunc {
	return StreamDialer(target, roots, func(ctx context.Context) (*relay.Conn, error) {
		conn, err := relay.DialPair(ctx, target.RelayURL, target.HostID, relay.DialOptions{Timeout: dialTimeout, Password: target.RelayPassword})
		return conn, DescribeRefusal(err)
	})
}

// StreamDialer opens one relay stream per connection and runs host TLS inside
// it. The caller owns relay admission, including any retry policy and errors.
func StreamDialer(target contracts.Target, roots *x509.CertPool, connect func(context.Context) (*relay.Conn, error)) remote.DialFunc {
	config := HostTLSConfig(target, roots)
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		// The tunnel has one destination, so the address net/http passes is
		// ignored on purpose: it names the host's origin, which only the TLS
		// name and the Host header need.
		ctx, cancel := context.WithTimeout(ctx, dialTimeout)
		defer cancel()
		connection, err := connect(ctx)
		if err != nil {
			return nil, err
		}
		stream, err := connection.OpenStream()
		if err != nil {
			_ = connection.Close()
			return nil, fmt.Errorf("the relay connected but would not open a stream: %w", err)
		}
		secure := tls.Client(stream, config)
		if err := secure.HandshakeContext(ctx); err != nil {
			_ = stream.Close()
			return nil, DescribeTLSError(err, target.ServerName)
		}
		return secure, nil
	}
}

// HostTLSConfig verifies the inner host independently of the relay.
func HostTLSConfig(target contracts.Target, roots *x509.CertPool) *tls.Config {
	config := hostTLSConfig(target.ServerName, roots)
	if target.HostSPKI == "" {
		return config
	}
	// A pinned host is identified by its TLS key. The relay's domain names
	// the relay, so a self-signed host certificate need not carry that name.
	// VerifyConnection replaces the default hostname/CA verification only
	// when the operator supplied a full out-of-band fingerprint.
	config.InsecureSkipVerify = true
	config.VerifyConnection = func(state tls.ConnectionState) error {
		if len(state.PeerCertificates) == 0 {
			return errors.New("the host did not present a TLS certificate")
		}
		leaf := state.PeerCertificates[0]
		actual, err := remote.SelfSignedFingerprint(*leaf)
		if err != nil || actual != target.HostSPKI {
			return errors.New("the host TLS key does not match the configured fingerprint")
		}
		trusted := x509.NewCertPool()
		trusted.AddCert(leaf)
		_, err = leaf.Verify(x509.VerifyOptions{Roots: trusted})
		return err
	}
	return config
}

// hostTLSConfig is the client half of the end-to-end handshake. Roots are the
// system trust store unless a test supplies its own: a host behind a relay
// presents the same public certificate it would present directly, so nothing
// is pinned here.
func hostTLSConfig(serverName string, roots *x509.CertPool) *tls.Config {
	return &tls.Config{
		ServerName: serverName,
		MinVersion: tls.VersionTLS12,
		RootCAs:    roots,
		// The host speaks HTTP/1.1 on its own listener; the relay copies bytes
		// and is not involved in this choice.
		NextProtos: []string{"http/1.1"},
	}
}

// DescribeRefusal turns the relay's typed handshake answer into something a
// person can act on. The codes are stable (relay.Code*), so the common cases get
// their own sentence instead of the generic one.
func DescribeRefusal(err error) error {
	if err == nil {
		return nil
	}
	var refusal *relay.HandshakeError
	if !errors.As(err, &refusal) {
		return fmt.Errorf("could not reach the relay: %v", err)
	}
	switch refusal.Code {
	case relay.CodeRelayPassword:
		return fmt.Errorf("enter or update the relay access password: %w", refusal)
	case relay.CodeUnauthorized:
		return errors.New("the relay does not recognize this device's token: pair with the host again")
	case relay.CodeHostOffline:
		return errors.New("the host is not connected to the relay right now")
	case relay.CodeUnknownHost:
		return errors.New("this relay does not serve that host id: check the #host-id part of the address")
	case relay.CodeTooManyStreams:
		return errors.New("the host already has as many connected clients as it accepts: close one and try again")
	case relay.CodeTooManyPairs:
		return errors.New("another pairing attempt is in flight for this host, or this device tried too often: wait a minute and try again")
	case relay.CodeScopeDenied:
		return errors.New("this device's token may not read the host: pair with a code from the host")
	}
	if refusal.Message != "" {
		return fmt.Errorf("the relay refused the connection (%s): %s", refusal.Code, refusal.Message)
	}
	return fmt.Errorf("the relay refused the connection with status %d", refusal.Status)
}

// DescribeTLSError says which half of the handshake failed. "Connection failed"
// hides the one failure a person can fix — a certificate issued for a different
// name — so that case is named exactly.
func DescribeTLSError(err error, serverName string) error {
	var hostname x509.HostnameError
	if errors.As(err, &hostname) {
		issued := ""
		if hostname.Certificate != nil {
			issued = hostname.Certificate.Subject.CommonName
		}
		if issued != "" {
			return fmt.Errorf("the host's certificate does not match this address: it was issued for %q, not %q", issued, serverName)
		}
		return fmt.Errorf("the host's certificate does not match this address: it has no name for %q", serverName)
	}
	var unknown x509.UnknownAuthorityError
	if errors.As(err, &unknown) {
		return fmt.Errorf("the host's certificate is not trusted by this device: %v", err)
	}
	var invalid x509.CertificateInvalidError
	if errors.As(err, &invalid) {
		return fmt.Errorf("the host's certificate is not usable for this connection: %v", err)
	}
	return fmt.Errorf("the secure connection to the host failed: %v", err)
}
