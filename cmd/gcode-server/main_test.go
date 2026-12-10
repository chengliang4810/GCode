package main

import (
	"bytes"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/storage"
)

func TestListenerSecurityRequiresTLSOutsideLoopback(t *testing.T) {
	var output bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)
	for _, test := range []struct {
		name, address string
		tls, allowed  bool
		refused       bool
		warning       bool
	}{
		{"IPv4 loopback", "127.0.0.1", false, false, false, false},
		{"IPv6 loopback", "::1", false, false, false, false},
		{"IPv4 all interfaces", "0.0.0.0", false, false, true, false},
		{"IPv6 all interfaces", "::", false, false, true, false},
		{"LAN plaintext", "192.168.1.2", false, false, true, false},
		{"LAN plaintext acknowledged", "192.168.1.2", false, true, false, true},
		{"LAN TLS", "192.168.1.2", true, false, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			output.Reset()
			err := checkListenerSecurity(&net.TCPAddr{IP: net.ParseIP(test.address), Port: 27655}, test.tls, test.allowed)
			if (err != nil) != test.refused {
				t.Fatalf("error = %v, wanted refusal %v", err, test.refused)
			}
			if got := strings.Contains(output.String(), "without TLS"); got != test.warning {
				t.Fatalf("warning = %q, wanted warning %v", output.String(), test.warning)
			}
		})
	}
}

func TestServerStartupFailurePersistsAndReleasesRuntimeLog(t *testing.T) {
	// This owns an ephemeral listener and profile, never an existing service.
	directory := t.TempDir()
	previousLog := log.Writer()
	stdout, stderr, err := runCLI(t, false, "--data-dir", directory, "--listen", "127.0.0.1:0", "--tls-cert", "unused.pem")
	if err == nil || !strings.Contains(err.Error(), "provide both --tls-cert and --tls-key") {
		t.Fatalf("run = %v", err)
	}
	if log.Writer() != previousLog {
		t.Fatal("server did not restore standard log output")
	}
	logData, err := os.ReadFile(filepath.Join(directory, "logs", "gcode.log"))
	if err != nil {
		t.Fatal(err)
	}
	connection, err := os.ReadFile(filepath.Join(directory, "logs", "connection", "gcode.log"))
	if err != nil {
		t.Fatal(err)
	}
	for text, data := range map[string][]byte{
		"GCode server listening":                connection,
		"provide both --tls-cert and --tls-key": logData,
	} {
		if !strings.Contains(string(data), text) || !strings.Contains(stderr, text) {
			t.Fatalf("missing %q in log %q or stderr %q", text, data, stderr)
		}
	}
	if strings.Contains(stderr, "runtime log write failed") {
		t.Fatalf("shutdown wrote after storage was closed: %s", stderr)
	}
	// 静态 token 已取消：首启只交付一次性配对码，且码不进任何日志或控制台。
	if _, err := os.Stat(filepath.Join(directory, "server.json")); !os.IsNotExist(err) {
		t.Fatalf("startup still writes the removed static token file: %v", err)
	}
	codeData, err := os.ReadFile(pairingCodePath(directory))
	if err != nil {
		t.Fatalf("first start wrote no pairing code file: %v", err)
	}
	code := strings.TrimSpace(string(codeData))
	if code == "" {
		t.Fatal("first start wrote an empty pairing code file")
	}
	for _, output := range []struct{ name, text string }{
		{"runtime log", string(logData)},
		{"stdout", stdout},
		{"stderr", stderr},
	} {
		if strings.Contains(output.text, code) {
			t.Fatalf("first start leaked the pairing code into %s: %q", output.name, output.text)
		}
	}
	replacement, err := storage.Open(storage.Options{Directory: directory})
	if err != nil {
		t.Fatalf("replacement could not open isolated storage: %v", err)
	}
	defer replacement.Close()
	writer, err := storage.OpenRuntimeLog(replacement)
	if err != nil {
		t.Fatalf("replacement could not acquire runtime log lock: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}
