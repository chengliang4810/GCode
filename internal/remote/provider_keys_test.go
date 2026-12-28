package remote

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestProviderKeyRevealRequiresAuthenticationAndDoesNotPublishSecrets(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := gcodehost.Open(gcodehost.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	provider := model.Provider{ID: "saved", Name: "Saved", Protocol: model.Chat,
		BaseURL: "https://example.com/v1", APIKey: "private-saved-key"}
	if err := core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}}); err != nil {
		t.Fatal(err)
	}
	devices, token := testPairedDevices(t, hostauth.Admin)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	defer host.Close()
	unpaired, err := NewClient(host.URL, strings.Repeat("x", minDeviceTokenLength))
	if err != nil {
		t.Fatal(err)
	}
	defer unpaired.Close()
	if _, err := unpaired.RevealProviderKey(ctx, provider.ID); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("unpaired key reveal: %v", err)
	}
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	key, err := client.RevealProviderKey(ctx, provider.ID)
	if err != nil || key != provider.APIKey {
		t.Fatal("authenticated client could not reveal the saved key")
	}
	response, err := client.request(ctx, http.MethodPost, "/v1/provider-key/reveal", providerKeyReveal{ID: provider.ID})
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("credential response permits caching")
	}
	if _, err := client.request(ctx, http.MethodGet, "/v1/provider-key/reveal?id=saved", nil); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("GET must not reveal provider keys: %v", err)
	}
	if _, err := client.RevealProviderKey(ctx, "missing"); err == nil {
		t.Fatal("missing provider returned a successful key")
	}
	if _, err := client.request(ctx, http.MethodPost, "/v1/provider-key/reveal", map[string]string{}); err == nil {
		t.Fatal("reveal without a provider ID was accepted")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := core.RevealProviderKey(canceled, provider.ID); err == nil {
		t.Fatal("canceled key read succeeded")
	}
	snapshot, err := client.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(snapshot)
	if err != nil || strings.Contains(string(data), provider.APIKey) || !snapshot.CustomProviders[0].HasAPIKey {
		t.Fatal("key reveal leaked the credential into a snapshot")
	}
	streamCtx, stop := context.WithCancel(ctx)
	defer stop()
	events, err := client.Subscribe(streamCtx)
	if err != nil {
		t.Fatal(err)
	}
	data, err = json.Marshal(<-events)
	if err != nil || strings.Contains(string(data), provider.APIKey) {
		t.Fatal("key reveal leaked the credential into events")
	}
}
