package hostauth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// 自签证书必须一次生成、重复读取指纹不变、私钥 0600，并且覆盖回环与监听地址。
func TestEnsureSelfSignedIsStableAndCovered(t *testing.T) {
	directory := t.TempDir()
	first, err := EnsureSelfSigned(directory, []string{"203.0.113.10"})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Fingerprint) != 64 {
		t.Fatalf("fingerprint = %q", first.Fingerprint)
	}
	if ShortFingerprint(first.Fingerprint) != first.Fingerprint[:16] {
		t.Fatalf("short fingerprint = %q", ShortFingerprint(first.Fingerprint))
	}
	if first.NotAfter.Before(time.Now().Add(SelfSignedValidity - 24*time.Hour)) {
		t.Fatalf("certificate validity is too short: %+v", first)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(first.PrivateKeyPath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Fatalf("private key permissions = %v, want 0600", info.Mode().Perm())
		}
	}

	second, err := EnsureSelfSigned(directory, []string{"203.0.113.10"})
	if err != nil {
		t.Fatal(err)
	}
	if second.Fingerprint != first.Fingerprint {
		t.Fatal("a second call reissued the certificate instead of loading it")
	}

	data, err := os.ReadFile(first.CertificatePath)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		t.Fatal("certificate is not PEM")
	}
	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, name := range certificate.DNSNames {
		names[name] = true
	}
	for _, ip := range certificate.IPAddresses {
		names[ip.String()] = true
	}
	for _, want := range []string{"localhost", "127.0.0.1", "203.0.113.10"} {
		if !names[want] {
			t.Fatalf("certificate does not cover %q: %+v", want, names)
		}
	}
	if _, err := tls.LoadX509KeyPair(first.CertificatePath, first.PrivateKeyPath); err != nil {
		t.Fatalf("the pair is not loadable: %v", err)
	}
}

// 过期证书必须重新签发：否则钉扎还在、连接全红，运维没有出口。
func TestEnsureSelfSignedReplacesAnExpiredCertificate(t *testing.T) {
	directory := t.TempDir()
	if _, err := EnsureSelfSigned(directory, []string{"127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	// 用一个自造的过期证书替换文件，模拟两年后。
	expired, key := expiredPair(t)
	if err := os.WriteFile(filepath.Join(directory, "tls-cert.pem"), expired, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "tls-key.pem"), key, 0o600); err != nil {
		t.Fatal(err)
	}
	renewed, err := EnsureSelfSigned(directory, []string{"127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if !renewed.NotAfter.After(expiredNotAfter) {
		t.Fatalf("expired certificate was kept: %+v", renewed)
	}
}

// expiredNotAfter 是测试里过期证书的固定到期时刻，用来断言"换新了"。
var expiredNotAfter = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

func expiredPair(t *testing.T) (certificatePEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := x509.Certificate{
		SerialNumber:          big.NewInt(7),
		Subject:               pkix.Name{CommonName: "expired"},
		NotBefore:             expiredNotAfter.Add(-time.Hour),
		NotAfter:              expiredNotAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
}

// 监听地址推导 SAN：具体地址给 IP，通配地址还要给本机主机名与接口地址。
func TestListenerSelfSignedHosts(t *testing.T) {
	loopback := ListenerSelfSignedHosts(&net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 27655})
	if len(loopback) != 1 || loopback[0] != "127.0.0.1" {
		t.Fatalf("loopback hosts = %v", loopback)
	}
	all := ListenerSelfSignedHosts(&net.TCPAddr{IP: net.ParseIP("0.0.0.0"), Port: 27655})
	if len(all) < 2 {
		t.Fatalf("wildcard hosts = %v", all)
	}
	if strings.Join(all, ",") == "" {
		t.Fatal("wildcard hosts are empty")
	}
}
