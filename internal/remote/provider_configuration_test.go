package remote

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/model"
	"gcode/internal/projection"
	"gcode/internal/storage"
)

func TestRemoteProviderConfigurationLifecycle(t *testing.T) {
	key := rand.Text()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "selected/model"}, {"id": key}}})
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"OK\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := gcodehost.Open(gcodehost.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	devices, adminToken := testPairedDevices(t, hostauth.Admin)
	controlToken := testDeviceToken(t, devices, hostauth.Control)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewTLSServer(handler)
	defer host.Close()
	clientFor := func(token string) *Client {
		t.Helper()
		client, err := NewClient(host.URL, token)
		if err != nil {
			t.Fatal(err)
		}
		client.http = &http.Client{Transport: host.Client().Transport}
		t.Cleanup(func() { _ = client.Close() })
		return client
	}
	admin, control := clientFor(adminToken), clientFor(controlToken)
	ctx := t.Context()
	config := model.Provider{ID: "parity", Name: "Fixture", Protocol: model.Chat, APIKey: key}
	var version uint64
	save := func(p model.Provider, preserve bool, client *Client) error {
		return client.SaveProvider(ctx, contracts.SaveProvider{Version: version, Provider: &contracts.ProviderInput{
			Provider: p, PreserveKey: preserve,
		}})
	}
	if err := save(config, false, admin); err != nil {
		t.Fatal(err)
	}
	read := func(client *Client, wantManage bool) contracts.ProviderConfiguration {
		t.Helper()
		result, err := client.ProviderConfigurations(ctx)
		if err != nil || result.CanManage != wantManage || len(result.Providers) != 1 {
			t.Fatalf("unexpected management access or provider count, error = %v", err)
		}
		encoded, err := json.Marshal(result)
		if err != nil || strings.Contains(string(encoded), key) || !result.Providers[0].HasAPIKey {
			t.Fatal("provider projection exposed a credential or omitted its presence")
		}
		return result.Providers[0]
	}
	if err := admin.FetchProviderModels(ctx, contracts.FetchProviderModels{ID: config.ID}); err == nil {
		t.Fatal("remote fetch without a base URL was accepted")
	}
	draft := read(admin, true)
	if draft.ModelFetch != nil || draft.CanFetchModels() {
		t.Fatal("fetch without a base URL created remote state")
	}
	version = contracts.ProviderConfigurationVersion(draft.Provider, draft.HasAPIKey)
	config.BaseURL = upstream.URL + "/v1"
	if err := save(config, false, admin); err != nil {
		t.Fatal(err)
	}
	before := read(control, false)
	if !before.CanFetchModels() || len(before.Provider.Models) != 0 {
		t.Fatal("empty model list prevented initial import")
	}
	read(admin, true)
	config = before.Provider
	version = contracts.ProviderConfigurationVersion(config, before.HasAPIKey)
	config.Models = []model.Model{{ID: "selected/model", ReasoningLevels: []string{"low", "high"}}}
	if err := save(config, true, control); err == nil || !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("control device could edit provider: %v", err)
	}
	if err := save(config, true, admin); err != nil {
		t.Fatal(err)
	}
	if err := save(config, true, admin); !errors.Is(err, contracts.ErrProviderConfigurationChanged) {
		t.Fatalf("stale editor did not fail with provider conflict: %v", err)
	}
	version = contracts.ProviderConfigurationVersion(config, true)
	moved := config
	moved.BaseURL += "/different"
	if err := save(moved, true, admin); err == nil {
		t.Fatal("host allowed the saved key to follow a changed endpoint")
	}
	for _, command := range []contracts.Operation{contracts.TestProvider{ID: "parity/selected/model"}, contracts.FetchProviderModels{ID: "parity"}} {
		if err := command.Apply(ctx, admin); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		current := read(admin, true)
		if current.ModelFetch != nil && current.ModelFetch.State == "ready" && len(current.ModelChecks) == 1 && current.ModelChecks[0].State == "ready" {
			if !slices.Equal(current.ModelFetch.Models, []string{"selected/model"}) {
				t.Fatal("unexpected fetched model list")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("upstream fetch or model connection test did not finish successfully")
		}
		time.Sleep(10 * time.Millisecond)
	}
	config.Models = nil
	if err := save(config, true, admin); err != nil {
		t.Fatal(err)
	}
	if len(read(admin, true).Provider.Models) != 0 {
		t.Fatal("removed model remains configured")
	}
	if err := admin.DeleteProvider(ctx, contracts.DeleteProvider{ID: config.ID, Version: version}); err == nil {
		t.Fatal("stale delete removed the changed provider")
	}
	current := read(admin, true)
	version = contracts.ProviderConfigurationVersion(current.Provider, current.HasAPIKey)
	if err := admin.DeleteProvider(ctx, contracts.DeleteProvider{ID: config.ID, Version: version}); err != nil {
		t.Fatal(err)
	}
	result, err := admin.ProviderConfigurations(ctx)
	if err != nil || len(result.Providers) != 0 {
		t.Fatalf("provider deletion did not settle: %v", err)
	}
}

func TestProjectModelChangesReachRemotePickerWithoutCredentials(t *testing.T) {
	host := newCommandHost(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	root := t.TempDir()
	profile := filepath.Join(root, ".gcode")
	if err := os.Mkdir(profile, 0700); err != nil {
		t.Fatal(err)
	}
	key := rand.Text()
	save := func(file string, data any) {
		t.Helper()
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(profile, file), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := model.Provider{ID: "project-only", Name: "Project", Protocol: model.Chat, BaseURL: "https://local.test", Models: []model.Model{{ID: "first"}}}
	save("models.json", []model.Provider{cfg})
	save("credentials.json", map[string]any{"providers": map[string]any{cfg.ID: map[string]any{"key": key, "baseUrl": cfg.BaseURL, "protocol": cfg.Protocol}}})
	if err := host.core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: root}}); err != nil {
		t.Fatal(err)
	}
	events, err := host.client.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var view contracts.Snapshot
	wait := func(expected string) {
		t.Helper()
		for {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case event, ok := <-events:
				if !ok {
					t.Fatal("closed project subscription")
				}
				view, _, err = projection.FoldEvent(view, event)
				if err != nil {
					t.Fatal(err)
				}
				if len(view.Projects) == 0 {
					continue
				}
				rows := view.ChoicesFor(view.Projects[0].ID)
				if len(rows.Models) != 1 || rows.Models[0].Label != expected {
					continue
				}
				raw, err := json.Marshal(view)
				if err != nil || strings.Contains(string(raw), key) || len(view.Models) != 0 || len(view.CustomProviders) != 0 {
					t.Fatal("project leaked credentials or replaced global providers")
				}
				return
			}
		}
	}
	wait("first")
	cfg.Models[0].ID = "second"
	save("models.json", []model.Provider{cfg})
	if err := host.client.RefreshModelCatalog(ctx, contracts.RefreshModelCatalog{ProjectID: view.Projects[0].ID}); err != nil {
		t.Fatal(err)
	}
	wait("second")
}
