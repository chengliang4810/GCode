package main

import (
	"encoding/json"
	"errors"
	"gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/remote"
	"gcode/internal/storage"
	"gcode/internal/testenv"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 校验必须能在未初始化的目录上给出结论，且不能顺手把目录创建出来。
func TestVerifyRejectsUninitialisedEntryWithoutCreatingIt(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "missing-entry")
	err := verifyEntry(directory)
	if err == nil {
		t.Fatal("an uninitialised entry must fail verification")
	}
	var coded codedError
	if !errors.As(err, &coded) || coded.code != exitUnhealthy {
		t.Fatalf("verify error = %v, want unhealthy exit", err)
	}
	if _, statErr := os.Stat(directory); !os.IsNotExist(statErr) {
		t.Fatal("verification created the configuration directory")
	}
}

// 同一个目录被运行中的宿主占着不是缺陷，但探针要能区分（EX_TEMPFAIL）。
func TestVerifyReportsBusyEntryWithoutTouchingIt(t *testing.T) {
	directory := t.TempDir()
	store, err := storage.Open(storage.Options{Directory: directory})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	before := testenv.DirectoryFingerprint(t, directory)
	err = verifyEntry(directory)
	var coded codedError
	if !errors.As(err, &coded) || coded.code != exitBusy {
		t.Fatalf("verify on a busy entry = %v, want busy exit", err)
	}
	after := testenv.DirectoryFingerprint(t, directory)
	if before != after {
		t.Fatal("verification mutated a busy entry")
	}
}

// 探针只认真正的 GCode 握手：别的 JSON 服务不能被当成自己。
func TestProbeAcceptsOnlyARealHandshake(t *testing.T) {
	core, devices := probeHost(t)
	// 握手免认证：空设备表也必须能应答 --probe。
	server := remote.Server{Core: core, Devices: devices, Meta: remote.HostMeta{ID: "b7f1c0de", StartedAt: time.Now()}, BootID: "boot"}
	handler, err := server.Handler()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	httpServer := &httptest.Server{Listener: listener, Config: &http.Server{Handler: handler}}
	httpServer.Start()
	defer httpServer.Close()

	if err := probeServer(listener.Addr().String(), false); err != nil {
		t.Fatalf("probe of a live GCode server failed: %v", err)
	}

	for _, response := range []map[string]any{
		{"hello": "private-response"},
		{"hostId": "private-response", "protocol": map[string]int{"current": remote.ProtocolVersion - 1}},
	} {
		other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(response)
		}))
		address := strings.TrimPrefix(other.URL, "http://")
		err := probeServer(address, false)
		other.Close()
		var coded codedError
		if !errors.As(err, &coded) || coded.code != exitUnhealthy || strings.Contains(err.Error(), "private-response") {
			t.Fatalf("unexpected probe failure for an incompatible service: %v", err)
		}
	}
}

// 自签证书由真实监听地址推导 SAN，并且必须能通过 --probe 的存活检查。
func TestSelfSignedCertificateServesTheHandshake(t *testing.T) {
	directory := t.TempDir()
	core, devices := probeHost(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	material, err := hostauth.EnsureSelfSigned(filepath.Join(directory, "tls"), hostauth.ListenerSelfSignedHosts(listener.Addr()))
	if err != nil {
		t.Fatal(err)
	}
	if material.Fingerprint == "" {
		t.Fatal("generated certificate has no fingerprint")
	}
	server := remote.Server{Core: core, Devices: devices, Meta: remote.HostMeta{ID: "b7f1c0de", StartedAt: time.Now(), TLS: true}, BootID: "boot"}
	handler, err := server.Handler()
	if err != nil {
		t.Fatal(err)
	}
	httpServer := &http.Server{Handler: handler}
	go func() { _ = httpServer.ServeTLS(listener, material.CertificatePath, material.PrivateKeyPath) }()
	defer httpServer.Close()
	if err := probeServer(listener.Addr().String(), true); err != nil {
		t.Fatalf("probe over a self-signed listener failed: %v", err)
	}
}

func probeHost(t *testing.T) (*host.Host, *remote.Devices) {
	t.Helper()
	store, err := storage.Open(storage.Options{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	core, err := host.Open(host.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := core.Close(); err != nil {
			t.Error(err)
		}
	})
	devices, err := remote.OpenDevices(store.ConfigDirectory())
	if err != nil {
		t.Fatal(err)
	}
	return core, devices
}
