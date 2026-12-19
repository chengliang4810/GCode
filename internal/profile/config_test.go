package profile

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func open(t *testing.T) *storage.Store {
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
	return store
}

func TestConfigFilesKeepCredentialsBoundToDestinations(t *testing.T) {
	store := open(t)
	original, err := Load(store)
	if err != nil {
		t.Fatal(err)
	}
	updated := original
	updated.Providers = []model.Provider{{ID: "local", Name: "inference", BaseURL: "https://first.invalid", Protocol: model.Chat, APIKey: "private-provider-value"}}
	updated.Settings.General.WebSearch = contracts.WebSearchSettings{Enabled: true, Endpoint: "https://search.invalid", Token: "private-search-value"}
	updated.Settings.Hooks = []contracts.HookRule{{ID: "hook", Type: "http", URL: "https://hook.invalid", Event: contracts.HookPreToolUse, Headers: map[string]string{"Authorization": "private-hook-value"}}}
	if err := Save(store, original, updated); err != nil {
		t.Fatal(err)
	}
	result, err := Load(store)
	if err != nil || !reflect.DeepEqual(result, updated) {
		t.Fatalf("round trip: %v", err)
	}
	for _, name := range []string{"settings.json", "models.json"} {
		path := filepath.Join(store.ConfigDirectory(), name)
		data, err := os.ReadFile(path)
		if err != nil || bytes.Contains(data, []byte("private-")) {
			t.Fatalf("%s exposed secret or failed: %v", name, err)
		}
		data = bytes.ReplaceAll(data, []byte(".invalid"), []byte(".example"))
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	result, err = Load(store)
	if err != nil || result.Providers[0].APIKey != "" || result.Settings.General.WebSearch.Token != "" || len(result.Settings.Hooks[0].Headers) != 0 {
		t.Fatalf("credentials moved across destinations: %v", err)
	}
}

func TestRejectedSaveRestoresCredentialFile(t *testing.T) {
	store := open(t)
	original, err := Load(store)
	if err != nil {
		t.Fatal(err)
	}
	initial := original
	initial.Settings.General.WebSearch = contracts.WebSearchSettings{Enabled: true, Endpoint: "https://first.invalid", Token: "first-value"}
	if err := Save(store, original, initial); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(store.ConfigDirectory(), "models.json"), 0700); err != nil {
		t.Fatal(err)
	}
	next := initial
	next.Providers = []model.Provider{{ID: "test", Name: "Test", APIKey: "second-value", Protocol: model.Chat}}
	if err := Save(store, initial, next); err == nil {
		t.Fatal("accepted directory as a file")
	}
	var result credentials
	if err := store.Load("credentials.json", &result); err != nil || len(result.Providers) > 0 || result.WebSearch.Token != "first-value" {
		t.Errorf("credentials not restored: %v", err)
	}
}
