package appconfig

import (
	"context"
	gcodehost "gcode/internal/host"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

// 配对是把一次性码换成设备凭据的唯一入口：配对成功后连接被保存并启用，
// 令牌只落在 connection.json 里，不出现在返回值与日志里。
func TestPairDeviceStoresTheIssuedCredential(t *testing.T) {
	hostStore, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := gcodehost.Open(gcodehost.Options{Storage: hostStore})
	if err != nil {
		_ = hostStore.Close()
		t.Fatal(err)
	}
	defer core.Close()
	devices, err := remote.OpenDevices(hostStore.ConfigDirectory())
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	server := remote.Server{Core: core, Devices: devices, Meta: remote.HostMeta{ID: "host1", Name: "Linux workstation"}}
	handler, err := server.Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/pair" {
			t.Errorf("unexpected extra request during pairing: %s", r.URL.Path)
		}
		handler.ServeHTTP(w, r)
	}))
	defer host.Close()

	clientStore, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer clientStore.Close()
	connections, err := OpenConnections(clientStore)
	if err != nil {
		t.Fatal(err)
	}

	info, err := connections.PairDevice(context.Background(), contracts.PairDeviceInput{
		Address: host.URL, PairingCode: code, DeviceName: "desk",
	})
	if err != nil {
		t.Fatalf("pairing failed: %v", err)
	}
	if !info.Enabled || !info.HasToken || info.URL != host.URL {
		t.Fatalf("paired connection = %+v", info)
	}
	saved := connections.Credentials()
	if saved.ID != "host1" || saved.Name != "Linux workstation" {
		t.Fatal("missing paired host identity")
	}
	if len(saved.Token) < 24 {
		t.Fatalf("the issued device token was not stored: %d chars", len(saved.Token))
	}
	if strings.Contains(info.URL, saved.Token) {
		t.Fatal("the connection info leaked the token")
	}
	// 宿主侧只留哈希，并且设备能立刻用这份凭据通过认证。
	if _, err := devices.Authorize(saved.Token); err != nil {
		t.Fatalf("the stored credential is not accepted by the host: %v", err)
	}
}

// 配对码错误时不得写入任何连接：用户可重试，旧连接不受影响。
func TestPairDeviceKeepsTheSavedConnectionOnFailure(t *testing.T) {
	hostStore, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := gcodehost.Open(gcodehost.Options{Storage: hostStore})
	if err != nil {
		_ = hostStore.Close()
		t.Fatal(err)
	}
	defer core.Close()
	devices, err := remote.OpenDevices(hostStore.ConfigDirectory())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := devices.BootstrapCode(); err != nil {
		t.Fatal(err)
	}
	server := remote.Server{Core: core, Devices: devices, Meta: remote.HostMeta{ID: "host1"}}
	handler, err := server.Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	defer host.Close()

	clientStore, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer clientStore.Close()
	connections, err := OpenConnections(clientStore)
	if err != nil {
		t.Fatal(err)
	}
	if err := connections.ConfigureConnection(context.Background(), contracts.ConnectionInput{
		URL: "https://kept.example", Token: strings.Repeat("k", 32), Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := connections.PairDevice(context.Background(), contracts.PairDeviceInput{
		Address: host.URL, PairingCode: "zzzzzzzz", DeviceName: "desk",
	}); err == nil {
		t.Fatal("a wrong pairing code was accepted")
	}
	if saved := connections.Credentials(); saved.URL != "https://kept.example" {
		t.Fatalf("a failed pairing replaced the saved connection: %+v", saved)
	}
}
