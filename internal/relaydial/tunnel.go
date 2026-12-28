// Package relaydial connects clients to a host over direct TLS or a relay stream.
package relaydial

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"gcode/internal/rtc"
	"net"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"gcode/internal/relay"
	"gcode/internal/remote"
)

const dialTimeout = 15 * time.Second

func direct(target contracts.Target) remote.DialFunc {
	if target.HostSPKI == "" {
		return nil
	}
	dialer := tls.Dialer{
		NetDialer: &net.Dialer{Timeout: dialTimeout},
		Config:    hostTLSConfig(target),
	}
	return dialer.DialContext
}

func NewClient(target contracts.Target, token string) (*remote.Client, error) {
	if target.Relay {
		if strings.HasPrefix(target.RelayURL, "wss://") && target.HostSPKI != "" {
			return newPeerClient(target, token, tunnel(target, token), rtc.STUN)
		}
		return remote.NewClientVia(target.Origin, token, preferLAN(target, tunnel(target, token)))
	}
	return remote.NewClientVia(target.Origin, token, direct(target))
}

func Pair(ctx context.Context, target contracts.Target, code, name string) (remote.Pairing, error) {
	dial := direct(target)
	if target.Relay {
		dial = preferLAN(target, streamDialer(hostTLSConfig(target), pairConnection(target)))
	}
	pairing, err := remote.Pair(ctx, target.Origin, dial, code, name)
	if err != nil {
		return remote.Pairing{}, err
	}
	if target.Relay && pairing.HostID != target.HostID {
		return remote.Pairing{}, contracts.TargetError("Could not verify the device identity.")
	}
	return pairing, nil
}

// preferLAN only chooses the connection. Never retry an HTTP operation after
// handing a socket to the caller. The same pinned TLS key authenticates both paths.
func preferLAN(target contracts.Target, viaRelay remote.DialFunc) remote.DialFunc {
	if target.LANAddress == "" || target.HostSPKI == "" {
		return viaRelay
	}
	local := direct(target)
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		probe, cancel := context.WithTimeout(ctx, 350*time.Millisecond)
		conn, err := local(probe, "tcp", target.LANAddress)
		cancel()
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return viaRelay(ctx, network, address)
	}
}

func tunnel(target contracts.Target, token string) remote.DialFunc {
	return streamDialer(hostTLSConfig(target), clientConnection(target, token))
}

func pairConnection(target contracts.Target) func(context.Context) (*relay.Conn, error) {
	return func(ctx context.Context) (*relay.Conn, error) {
		conn, err := relay.DialPair(ctx, target.RelayURL, target.HostID, relay.DialOptions{Timeout: dialTimeout, Password: target.RelayPassword})
		return conn, describeRefusal(err)
	}
}

func clientConnection(target contracts.Target, token string) func(context.Context) (*relay.Conn, error) {
	options := relay.DialOptions{Timeout: dialTimeout, Password: target.RelayPassword}
	return func(ctx context.Context) (*relay.Conn, error) {
		// A canceled subscription may still occupy its relay slot. No host request has been sent yet.
		backoff := [...]time.Duration{25 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond}
		for attempt := 0; ; attempt++ {
			conn, err := relay.DialClient(ctx, target.RelayURL, target.HostID, token, options)
			var refusal *relay.HandshakeError
			if err == nil || attempt == len(backoff) || !errors.As(err, &refusal) || refusal.Code != relay.CodeTooManyStreams {
				return conn, describeRefusal(err)
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff[attempt]):
			}
		}
	}
}

func streamDialer(config *tls.Config, connect func(context.Context) (*relay.Conn, error)) remote.DialFunc {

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
			return nil, describeTLSError(err, config.ServerName)
		}
		return secure, nil
	}
}

func hostTLSConfig(target contracts.Target) *tls.Config {
	config := &tls.Config{ServerName: target.ServerName, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}}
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
		actual, err := hostauth.SelfSignedFingerprint(*leaf)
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

func describeRefusal(err error) error {
	if err == nil {
		return nil
	}
	var refusal *relay.HandshakeError
	if !errors.As(err, &refusal) {
		return fmt.Errorf("could not reach the relay: %w", err)
	}
	switch refusal.Code {
	case relay.CodeRelayPassword:
		return fmt.Errorf("enter or update the relay access password: %w", refusal)
	case relay.CodeUnauthorized:
		return fmt.Errorf("the relay does not recognize this device's token: pair with the host again: %w", refusal)
	case relay.CodeHostOffline:
		return fmt.Errorf("the host is not connected to the relay right now: %w", refusal)
	case relay.CodeUnknownHost:
		return fmt.Errorf("this relay does not serve that host id: check the #host-id part of the address: %w", refusal)
	case relay.CodeTooManyStreams:
		return fmt.Errorf("the host already has as many connected clients as it accepts: close one and try again: %w", refusal)
	case relay.CodeTooManyPairs:
		return fmt.Errorf("another pairing attempt is in flight for this host, or this device tried too often: wait a minute and try again: %w", refusal)
	case relay.CodeScopeDenied:
		return fmt.Errorf("this device's token may not read the host: pair with a code from the host: %w", refusal)
	}
	return refusal
}

func describeTLSError(err error, serverName string) error {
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
		return fmt.Errorf("the host's certificate is not trusted by this device: %w", err)
	}
	var invalid x509.CertificateInvalidError
	if errors.As(err, &invalid) {
		return fmt.Errorf("the host's certificate is not usable for this connection: %w", err)
	}
	return fmt.Errorf("the secure connection to the host failed: %w", err)
}
