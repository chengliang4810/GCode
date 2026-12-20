package hostauth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SelfSignedValidity keeps the certificate usable for two years without a CA.
// Renewal is a manual act: rotating it changes the pinned fingerprint, so every
// paired device has to pair again.
const SelfSignedValidity = 825 * 24 * time.Hour

// SelfSignedCertificate is one generated or loaded certificate plus the value a
// client pins. The fingerprint is the SHA-256 of the leaf's SPKI, not of the
// certificate bytes: reissuing with the same key keeps clients working, which
// is why callers must print and record it.
type SelfSignedCertificate struct {
	CertificatePath string
	PrivateKeyPath  string
	Fingerprint     string
	NotAfter        time.Time
}

// EnsureSelfSigned loads the certificate pair under directory, generating one
// the first time. Hosts are the IPs and names the listener answers on; loopback
// names are always added because tunnels and local probes use them.
func EnsureSelfSigned(directory string, hosts []string) (SelfSignedCertificate, error) {
	names := selfSignedNames(hosts)
	if len(names) == 0 {
		return SelfSignedCertificate{}, errors.New("a self-signed certificate needs at least one host")
	}
	certificatePath := filepath.Join(directory, "tls-cert.pem")
	keyPath := filepath.Join(directory, "tls-key.pem")
	if existing, ok, err := loadSelfSigned(certificatePath, keyPath); err != nil {
		return SelfSignedCertificate{}, err
	} else if ok {
		return existing, nil
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return SelfSignedCertificate{}, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return SelfSignedCertificate{}, err
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return SelfSignedCertificate{}, err
	}
	now := time.Now()
	template := x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: names[0], Organization: []string{"GCode"}},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(SelfSignedValidity),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	for _, name := range names {
		if ip := net.ParseIP(name); ip != nil {
			template.IPAddresses = append(template.IPAddresses, ip)
			continue
		}
		template.DNSNames = append(template.DNSNames, name)
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		return SelfSignedCertificate{}, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return SelfSignedCertificate{}, err
	}
	if err := writePEM(keyPath, "PRIVATE KEY", keyDER, 0o600); err != nil {
		return SelfSignedCertificate{}, err
	}
	if err := writePEM(certificatePath, "CERTIFICATE", der, 0o644); err != nil {
		return SelfSignedCertificate{}, err
	}
	return describeSelfSigned(certificatePath, keyPath)
}

// SelfSignedFingerprint is the pinned value: the SHA-256 of the leaf's SPKI as
// lowercase hex. It is also what the host prints for out-of-band verification.
func SelfSignedFingerprint(certificate x509.Certificate) (string, error) {
	sum := sha256.Sum256(certificate.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:]), nil
}

// ShortFingerprint is the human comparison value shown beside a pairing code.
func ShortFingerprint(fingerprint string) string {
	fingerprint = strings.ToLower(strings.TrimSpace(fingerprint))
	if len(fingerprint) <= 16 {
		return fingerprint
	}
	return fingerprint[:16]
}

func loadSelfSigned(certificatePath, keyPath string) (SelfSignedCertificate, bool, error) {
	certificatePEM, err := os.ReadFile(certificatePath)
	if errors.Is(err, os.ErrNotExist) {
		return SelfSignedCertificate{}, false, nil
	}
	if err != nil {
		return SelfSignedCertificate{}, false, err
	}
	keyPEM, err := os.ReadFile(keyPath)
	if errors.Is(err, os.ErrNotExist) {
		return SelfSignedCertificate{}, false, nil
	}
	if err != nil {
		return SelfSignedCertificate{}, false, err
	}
	pair, err := tls.X509KeyPair(certificatePEM, keyPEM)
	if err != nil {
		return SelfSignedCertificate{}, false, fmt.Errorf("read self-signed certificate: %w", err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return SelfSignedCertificate{}, false, err
	}
	if time.Now().After(leaf.NotAfter) {
		return SelfSignedCertificate{}, false, nil
	}
	fingerprint, err := SelfSignedFingerprint(*leaf)
	if err != nil {
		return SelfSignedCertificate{}, false, err
	}
	return SelfSignedCertificate{
		CertificatePath: certificatePath,
		PrivateKeyPath:  keyPath,
		Fingerprint:     fingerprint,
		NotAfter:        leaf.NotAfter,
	}, true, nil
}

func describeSelfSigned(certificatePath, keyPath string) (SelfSignedCertificate, error) {
	pair, err := tls.LoadX509KeyPair(certificatePath, keyPath)
	if err != nil {
		return SelfSignedCertificate{}, err
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return SelfSignedCertificate{}, err
	}
	fingerprint, err := SelfSignedFingerprint(*leaf)
	if err != nil {
		return SelfSignedCertificate{}, err
	}
	return SelfSignedCertificate{
		CertificatePath: certificatePath,
		PrivateKeyPath:  keyPath,
		Fingerprint:     fingerprint,
		NotAfter:        leaf.NotAfter,
	}, nil
}

func selfSignedNames(hosts []string) []string {
	seen := map[string]bool{}
	names := []string{}
	add := func(name string) {
		name = strings.TrimSpace(strings.ToLower(name))
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		names = append(names, name)
	}
	for _, host := range hosts {
		add(host)
	}
	add("localhost")
	add("127.0.0.1")
	add("::1")
	return names
}

func writePEM(path, kind string, der []byte, mode os.FileMode) error {
	block := pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der})
	if block == nil {
		return errors.New("encode PEM failed")
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".tls-*")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer os.Remove(name)
	if err := temp.Chmod(mode); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(block); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// ListenerSelfSignedHosts derives the SAN hosts the certificate must cover from
// the listen address: a concrete address covers its IP, a wildcard covers the
// machine's own addresses so the operator can reach it either way.
func ListenerSelfSignedHosts(address net.Addr) []string {
	hosts := []string{}
	tcp, ok := address.(*net.TCPAddr)
	if !ok {
		return hosts
	}
	hosts = append(hosts, tcp.IP.String())
	if tcp.IP.IsUnspecified() {
		if hostname, err := os.Hostname(); err == nil {
			hosts = append(hosts, hostname)
		}
		if addresses, err := net.InterfaceAddrs(); err == nil {
			for _, interfaceAddress := range addresses {
				if network, ok := interfaceAddress.(*net.IPNet); ok {
					hosts = append(hosts, network.IP.String())
				}
			}
		}
	}
	return hosts
}
