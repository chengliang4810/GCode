package remote

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/storage"
)

func TestGlobalInstructionsRemoteHostAndAuthentication(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := gcodehost.Open(gcodehost.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	devices, token := testPairedDevices(t, hostauth.Admin)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	defer host.Close()
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.WriteGlobalInstructions(t.Context(), "", "远程宿主指令"); err != nil {
		t.Fatal(err)
	}
	if err := client.WriteGlobalInstructions(t.Context(), "", "stale"); err == nil {
		t.Fatal("accepted stale baseline")
	}
	text, err := client.ReadGlobalInstructions(t.Context())
	if err != nil || text != "远程宿主指令" {
		t.Fatalf("remote instructions: %q %v", text, err)
	}
	data, err := os.ReadFile(filepath.Join(store.ConfigDirectory(), "AGENTS.md"))
	if err != nil || string(data) != text {
		t.Fatalf("host file mismatch: %q %v", data, err)
	}
	anonymous, err := http.NewRequestWithContext(t.Context(), http.MethodGet, host.URL+"/v1/instructions", nil)
	if err != nil {
		t.Fatal(err)
	}
	anonymous.Header.Set(ProtocolHeader, strconv.Itoa(ProtocolVersion))
	response, err := http.DefaultClient.Do(anonymous)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated instructions answered %d", response.StatusCode)
	}
}
