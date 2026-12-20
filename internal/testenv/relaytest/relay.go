package relaytest

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gcode/internal/hostauth"
	"gcode/internal/hostrelay"
	"gcode/internal/relay"
	"gcode/internal/remote"
)

type Host struct {
	URL      string
	Identity hostauth.Identity
	Devices  *remote.Devices
	Token    string
	Relay    *relay.Server
	Password string
	bridge   *hostrelay.Bridge
}

func New(t *testing.T) *Host {
	t.Helper()
	server, err := relay.NewServer(relay.Options{Limits: relay.DefaultLimits(), Logger: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := server.Handler()
	if err != nil {
		t.Fatal(err)
	}
	endpoint := httptest.NewServer(handler)
	t.Cleanup(endpoint.Close)
	t.Cleanup(server.Hub().Close)
	host := Register(t, "ws"+strings.TrimPrefix(endpoint.URL, "http"), "")
	host.Relay = server
	bootstrap, _, err := host.Devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := host.Devices.Pair(bootstrap, "local"); err != nil {
		t.Fatal(err)
	}
	code, _, err := host.Devices.IssueCode()
	if err != nil {
		t.Fatal(err)
	}
	_, host.Token, err = host.Devices.Pair(code, "client")
	if err != nil {
		t.Fatal(err)
	}
	return host
}

func Register(t *testing.T, url, password string) *Host {
	t.Helper()
	dir := t.TempDir()
	identity, err := hostauth.EnsureIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	devices, err := remote.OpenDevices(dir)
	if err != nil {
		t.Fatal(err)
	}
	return &Host{URL: url, Identity: identity, Devices: devices, Password: password}
}

func (h *Host) Address(t *testing.T, certificate tls.Certificate) string {
	t.Helper()
	pin, err := hostauth.SelfSignedFingerprint(*certificate.Leaf)
	if err != nil {
		t.Fatal(err)
	}
	return h.URL + "#" + h.Identity.ID + "@sha256=" + pin
}

func (h *Host) SyncDevices() { h.bridge.SyncDevices() }

func (h *Host) Serve(t *testing.T, handler http.Handler, certificate tls.Certificate, pair http.Handler) {
	t.Helper()
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	config := &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}}
	h.bridge = hostrelay.NewBridge(server, config, pair, h.URL, h.Identity, h.Devices, h.Password)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	ended := make(chan error, 1)
	go func() { ended <- h.bridge.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-ended; err != nil {
			t.Error(err)
		}
		_ = server.Close()
	})
	deadline := time.Now().Add(10 * time.Second)
	for {
		ok, err := h.bridge.Status()
		if ok {
			return
		}
		if err != nil || time.Now().After(deadline) {
			t.Fatalf("register with relay: %v", err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func Certificate(t *testing.T, names ...string) (tls.Certificate, *x509.CertPool) {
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
