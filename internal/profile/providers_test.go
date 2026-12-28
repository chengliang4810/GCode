package profile

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/providerlogo"
	"gcode/internal/providers"
)

func TestProviderModelKeyAcrossScopes(t *testing.T) {
	valid := model.Provider{ID: "a", Name: "First", Protocol: model.Chat, BaseURL: "https://first.test", Models: []model.Model{{ID: "b/c"}}}
	invalid := model.Provider{ID: "a/b", Name: "Second", Protocol: model.Chat, BaseURL: "https://second.test", Models: []model.Model{{ID: "c"}}}
	other := invalid
	other.ID = "other"
	for _, test := range []struct {
		name            string
		global, project []model.Provider
		invalidFile     string
	}{
		{"global last", []model.Provider{valid, invalid}, nil, "models.json"},
		{"global first", []model.Provider{invalid, valid}, nil, "models.json"},
		{"global plus project", []model.Provider{valid}, []model.Provider{invalid}, "project models.json"},
		{"project first", nil, []model.Provider{invalid, valid}, "project models.json"},
		{"project last", nil, []model.Provider{valid, invalid}, "project models.json"},
		{"slash in global model", []model.Provider{valid}, []model.Provider{other}, ""},
		{"slash in project model", []model.Provider{other}, []model.Provider{valid}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			store, cwd := open(t), t.TempDir()
			if err := store.Save("models.json", test.global); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(cwd, ".gcode")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(test.project)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "models.json"), raw, 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(store)
			if err == nil {
				cfg, err = cfg.Project(store.ConfigDirectory(), cwd)
			}
			if test.invalidFile != "" {
				if err == nil || !strings.Contains(err.Error(), test.invalidFile) || !strings.Contains(err.Error(), "provider ID") {
					t.Fatalf("expected provider ID error from %s, got %v", test.invalidFile, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			choices := providers.Choices(cfg.Providers)
			selected := contracts.ModelByID(choices.Models, "a/b/c")
			p, m, err := providers.Resolve(cfg.Providers, selected.ID)
			if err != nil || len(choices.Models) != 2 || selected.ProviderID != "a" || p.BaseURL != valid.BaseURL || m.ID != "b/c" {
				t.Fatalf("choices = %+v, endpoint = %q, model = %q, err = %v", choices, p.BaseURL, m.ID, err)
			}
		})
	}
}

func TestProviderLogoImportAndReloadByteLimit(t *testing.T) {
	const svg = `<svg><path d="M0 0L1 1"/></svg>`
	for extra := range 4 {
		size := providerlogo.MaxBytes + extra
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			data := svg + strings.Repeat(" ", size-len(svg))
			logo := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(data))
			raw := `{"id":"site","name":"Site","protocol":"openai-chat","logo":"` + logo + `"}`
			var p model.Provider
			if err := json.Unmarshal([]byte(raw), &p); err != nil {
				t.Fatal(err)
			}
			save := contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: p}}
			if err := save.Validate(); (err == nil) != (extra == 0) {
				t.Errorf("import validation = %v", err)
			}
			store := open(t)
			if err := store.Save("models.json", []model.Provider{p}); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(store)
			if (err == nil) != (extra == 0) {
				t.Fatalf("reload validation = %v", err)
			}
			if extra == 0 && (len(cfg.Providers) != 1 || cfg.Providers[0].Logo != logo) {
				t.Fatal("exact-limit logo changed on reload")
			}
		})
	}
}
