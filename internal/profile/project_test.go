package profile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestProjectSettingsAndCredentialsStayScoped(t *testing.T) {
	base := Config{Settings: contracts.DefaultSettings(), Providers: []model.Provider{{ID: "source", Name: "Direct", Protocol: model.Chat, BaseURL: "https://source.test", APIKey: "original", Models: []model.Model{{ID: "coding"}}}}}
	base.Settings.General.Shell = "powershell"
	project := t.TempDir()
	dir := filepath.Join(project, ".gcode")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	save := func(file string, v any) {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, file), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	save("settings.json", map[string]any{"general": map[string]any{"shell": "bash", "threadNamingModel": "first-message", "webSearch": map[string]bool{"enabled": false}, "subagentConcurrency": 2}})
	provider := base.Providers[0]
	provider.APIKey = ""
	provider.Name = "Project"
	save("models.json", []model.Provider{provider})
	keys := credentials{Providers: map[string]providerSecret{"source": {model.Chat, provider.BaseURL, "project"}}}
	save("credentials.json", keys)
	cfg, err := base.Project(project)
	if err != nil {
		t.Fatal(err)
	}
	g := cfg.Settings.General
	if g.Shell != "bash" || g.ThreadNamingModel != "first-message" || g.SubagentConcurrency != 2 || g.WebSearch.Enabled || cfg.Providers[0].APIKey != "project" || cfg.Providers[0].Name != "Project" {
		t.Fatal("project configuration not applied")
	}
	other, err := base.Project(t.TempDir())
	if err != nil || !reflect.DeepEqual(base, other) || base.Providers[0].APIKey != "original" || base.Settings.General.Shell != "powershell" {
		t.Fatal("overrides escaped the project")
	}
	keys.Providers["source"] = providerSecret{model.Messages, provider.BaseURL, "wrong-protocol"}
	save("credentials.json", keys)
	same, err := base.Project(project)
	if err != nil || same.Providers[0].APIKey != "" {
		t.Fatal("project provider inherited a global key or a key for another protocol")
	}
	provider.BaseURL = "https://other.test"
	save("models.json", []model.Provider{provider})
	if _, err := base.Project(project); err == nil {
		t.Fatal("allowed a project to redirect a global provider")
	}
	provider.ID = "other"
	save("models.json", []model.Provider{provider})
	added, err := base.Project(project)
	if err != nil || len(added.Providers) != 2 || added.Providers[1].APIKey != "" {
		t.Fatal("provider did not use separate credentials")
	}
}

func TestProjectRejectsInvalidOverrides(t *testing.T) {
	project := t.TempDir()
	dir := filepath.Join(project, ".gcode")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	base := Config{Settings: contracts.DefaultSettings()}
	for _, raw := range []string{
		"{\"general\":{\"shell\":\"unknown\"}}",
		"{\"general\":{\"subagentConcurrency\":-1}}",
		"{\"general\":{\"webSearch\":{\"token\":\"incorrect\"}}}",
		"{\"general\":{\"threadNamingModel\":\" \"}}",
		"{}{}",
	} {
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := base.Project(project); err == nil {
			t.Fatal("accepted invalid project file")
		}
	}
}
