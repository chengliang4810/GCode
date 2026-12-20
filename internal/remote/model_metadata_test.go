package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/storage"
)

func TestRemoteModelMetadataReadsHostCacheAndRequiresAuthentication(t *testing.T) {
	store, err := storage.Open(storage.Options{Directory: t.TempDir()})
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
	anonymous, err := http.NewRequestWithContext(t.Context(), http.MethodGet, host.URL+"/v1/model-metadata?id=deepseek-v4-pro", nil)
	if err != nil {
		t.Fatal(err)
	}
	anonymous.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
	response, err := http.DefaultClient.Do(anonymous)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("metadata endpoint answered %d without a device token", response.StatusCode)
	}
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result, err := client.LookupModelMetadata(context.Background(), contracts.ModelQuery{ID: "deepseek-v4-pro", BaseURL: "https://api.deepseek.com/v1"})
	if err != nil || !result.Found || result.ContextWindow != 1048576 {
		t.Fatalf("remote host cache lookup=%+v error=%v", result, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.LookupModelMetadata(ctx, contracts.ModelQuery{ID: "anything"}); err == nil {
		t.Fatal("canceled query succeeded")
	}
}
