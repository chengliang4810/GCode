package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

// 校验必须能在未初始化的目录上给出结论，且不能顺手把目录创建出来。
func TestVerifyRejectsUninitialisedEntryWithoutCreatingIt(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "missing-entry")
	err := verifyEntry(directory)
	if err == nil {
		t.Fatal("an uninitialised entry must fail verification")
	}
	var coded codedError
	if !asCodedError(err, &coded) || coded.code != exitUnhealthy {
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
	before, _, err := storage.DirectoryFingerprint(directory)
	if err != nil {
		t.Fatal(err)
	}
	err = verifyEntry(directory)
	var coded codedError
	if !asCodedError(err, &coded) || coded.code != exitBusy {
		t.Fatalf("verify on a busy entry = %v, want busy exit", err)
	}
	after, _, err := storage.DirectoryFingerprint(directory)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatal("verification mutated a busy entry")
	}
}

// 探针只认真正的 GCode 握手：别的 JSON 服务不能被当成自己。
func TestProbeAcceptsOnlyARealHandshake(t *testing.T) {
	core := stubCore{}
	// 握手免认证：空设备表也必须能应答 --probe。
	devices, err := remote.OpenDevices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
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

	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"hello": "world"})
	}))
	defer other.Close()
	address := strings.TrimPrefix(other.URL, "http://")
	var coded codedError
	if err := probeServer(address, false); !asCodedError(err, &coded) || coded.code != exitUnhealthy {
		t.Fatalf("probe of a foreign service = %v, want unhealthy exit", err)
	}
}

// 自签证书由真实监听地址推导 SAN，并且必须能通过 --probe 的存活检查。
func TestSelfSignedCertificateServesTheHandshake(t *testing.T) {
	directory := t.TempDir()
	core := stubCore{}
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
	devices, err := remote.OpenDevices(t.TempDir())
	if err != nil {
		t.Fatal(err)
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

type stubCore struct{ contracts.Service }

// asCodedError 是 errors.As 的本地包装，避免测试里重复写类型断言。
func asCodedError(err error, target *codedError) bool {
	for err != nil {
		if coded, ok := err.(codedError); ok {
			*target = coded
			return true
		}
		unwrapper, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = unwrapper.Unwrap()
	}
	return false
}
