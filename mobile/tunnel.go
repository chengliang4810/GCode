package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"time"

	"gcode/internal/relay"
)

// tunnelDialer returns the function the remote client uses to open each
// connection to the host.
//
// Every request gets its own relay stream: the relay serves one client
// connection as exactly one stream, and the host's event subscription holds its
// connection open for as long as the phone is connected, so sharing one stream
// between requests would block every other request behind it.
//
// Inside the stream the phone runs the host's TLS. The relay only copies bytes,
// so the certificate the phone checks is the host's own; the relay could not
// read the session even if it wanted to.
func tunnelDialer(target hostTarget, token string) func(ctx context.Context, network, address string) (net.Conn, error) {
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		// The tunnel has one destination, so the address net/http passes is
		// ignored on purpose: it names the host's origin, which only the TLS
		// name and the Host header need.
		connection, err := relay.DialClient(ctx, target.relayURL, target.hostID, token, relay.DialOptions{Timeout: 15 * time.Second})
		if err != nil {
			return nil, describeRelayRefusal(err)
		}
		stream, err := connection.OpenStream()
		if err != nil {
			_ = connection.Close()
			return nil, fmt.Errorf("the relay connected but would not open a stream: %w", err)
		}
		secure := tls.Client(stream, hostTLSConfig(target.serverName))
		if err := secure.HandshakeContext(ctx); err != nil {
			_ = stream.Close()
			return nil, describeTLSFailure(err, target.serverName)
		}
		return secure, nil
	}
}

// pairTunnelDialer is the same tunnel for a phone that has no token yet. It
// rides the relay's pairing stream: unauthenticated by design, one at a time
// per host, and inside it the host answers POST /v1/pair and nothing else.
//
// Pairing is what creates the token every later connection presents, so this is
// the one request a new phone can make. The host's certificate is still checked
// inside the tunnel, so the code travels encrypted and the relay sees nothing.
func pairTunnelDialer(target hostTarget) func(ctx context.Context, network, address string) (net.Conn, error) {
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		connection, err := relay.DialPair(ctx, target.relayURL, target.hostID, relay.DialOptions{Timeout: 15 * time.Second})
		if err != nil {
			return nil, describeRelayRefusal(err)
		}
		stream, err := connection.OpenStream()
		if err != nil {
			_ = connection.Close()
			return nil, fmt.Errorf("the relay connected but would not open a stream: %w", err)
		}
		secure := tls.Client(stream, hostTLSConfig(target.serverName))
		if err := secure.HandshakeContext(ctx); err != nil {
			_ = stream.Close()
			return nil, describeTLSFailure(err, target.serverName)
		}
		return secure, nil
	}
}

// testRoots replaces the system trust store for a test that presents a
// certificate it made itself. It is nil in the app, where the phone's own store
// is the only thing that can vouch for a host.
var testRoots *x509.CertPool

// hostTLSConfig is the client half of the end-to-end handshake. Roots are the
// phone's system trust store: a host behind a relay presents the same public
// certificate it would present directly, so there is nothing to pin here.
func hostTLSConfig(serverName string) *tls.Config {
	return &tls.Config{
		ServerName: serverName,
		MinVersion: tls.VersionTLS12,
		RootCAs:    testRoots,
		// The host speaks HTTP/1.1 on its own listener; the relay copies bytes
		// and is not involved in this choice.
		NextProtos: []string{"http/1.1"},
	}
}

// describeRelayRefusal turns the relay's typed handshake answer into something a
// person can act on. The codes are stable (relay.Code*), so the common cases get
// their own sentence instead of the generic one.
func describeRelayRefusal(err error) error {
	var refusal *relay.HandshakeError
	if !errors.As(err, &refusal) {
		return fmt.Errorf("could not reach the relay: %v", err)
	}
	switch refusal.Code {
	case relay.CodeUnauthorized:
		return errors.New("the relay does not recognize this phone's token: pair with the host again")
	case relay.CodeHostOffline:
		return errors.New("the host is not connected to the relay right now")
	case relay.CodeUnknownHost:
		return errors.New("this relay does not serve that host id: check the #host-id part of the address")
	case relay.CodeTooManyStreams:
		return errors.New("the host already has as many connected phones as it accepts: close one and try again")
	case relay.CodeTooManyPairs:
		return errors.New("Another pairing attempt is already running for this host, or this phone tried too often: wait a minute and try again.")
	case relay.CodeScopeDenied:
		return errors.New("this phone's token may not read the host: pair with a code from the host")
	}
	if refusal.Message != "" {
		return fmt.Errorf("the relay refused the connection (%s): %s", refusal.Code, refusal.Message)
	}
	return fmt.Errorf("the relay refused the connection with status %d", refusal.Status)
}

// describeTLSFailure says which half of the handshake failed. "Connection
// failed" hides the one failure a person can fix — a certificate issued for a
// different name — so that case is named exactly.
func describeTLSFailure(err error, serverName string) error {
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
		return fmt.Errorf("the host's certificate is not trusted by this phone: %v", err)
	}
	var invalid x509.CertificateInvalidError
	if errors.As(err, &invalid) {
		return fmt.Errorf("the host's certificate is not usable for this connection: %v", err)
	}
	return fmt.Errorf("the secure connection to the host failed: %v", err)
}
