package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/relaydial"
)

// selfSigned makes a certificate for the given names and returns it with a pool
// that trusts it, which is what a test host behind the tunnel presents.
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

// handshakeAgainst runs one TLS client handshake against a server presenting the
// given certificate and returns the handshake error, which is what the tunnel
// has to explain to a person. It uses a real loopback socket rather than an
// in-memory pipe: the pipe has no buffer, so a server that finishes writing after
// the client stopped reading would stall the test instead of the handshake.
func handshakeAgainst(t *testing.T, certificate tls.Certificate, serverName string, roots *x509.CertPool) error {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	served := make(chan struct{})
	go func() {
		defer close(served)
		raw, err := listener.Accept()
		if err != nil {
			return
		}
		defer raw.Close()
		secure := tls.Server(raw, &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12})
		_ = secure.Handshake()
	}()
	raw, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer raw.Close()
	config := relaydial.HostTLSConfig(contracts.Target{ServerName: serverName}, roots)
	secure := tls.Client(raw, config)
	_ = raw.SetDeadline(time.Now().Add(5 * time.Second))
	handshakeErr := secure.Handshake()
	_ = raw.Close()
	<-served
	return handshakeErr
}

// TestTunnelTLSVerifiesTheHostName is the end-to-end check of the tunnel's
// trust: a certificate for the host is accepted, and one for a different name is
// rejected with a sentence that names the mismatch.
func TestTunnelTLSVerifiesTheHostName(t *testing.T) {
	certificate, roots := selfSigned(t, "gcode.yixi.top")
	if err := handshakeAgainst(t, certificate, "gcode.yixi.top", roots); err != nil {
		t.Fatalf("a certificate for the host was rejected: %v", err)
	}

	err := handshakeAgainst(t, certificate, "other.example", roots)
	if err == nil {
		t.Fatal("a certificate for another name was accepted")
	}
	described := relaydial.DescribeTLSError(err, "other.example").Error()
	for _, want := range []string{"does not match", "other.example", "gcode.yixi.top"} {
		if !strings.Contains(described, want) {
			t.Fatalf("the mismatch was not named: %q is missing from %q", want, described)
		}
	}
}

// TestTunnelTLSRejectsAnUnknownAuthority keeps an interception from looking like
// a working connection: the certificate has to chain to a trust root.
func TestTunnelTLSRejectsAnUnknownAuthority(t *testing.T) {
	certificate, _ := selfSigned(t, "gcode.yixi.top")
	err := handshakeAgainst(t, certificate, "gcode.yixi.top", x509.NewCertPool())
	if err == nil {
		t.Fatal("a certificate from an unknown authority was accepted")
	}
	described := relaydial.DescribeTLSError(err, "gcode.yixi.top").Error()
	if !strings.Contains(described, "not trusted") {
		t.Fatalf("an untrusted certificate was not named: %q", described)
	}
}
