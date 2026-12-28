package host

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestProjectModelChoicesAndRequestsUseTheSameScope(t *testing.T) {
	type request struct{ Model, Auth string }
	calls := make(chan request, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input request
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
			http.Error(w, "invalid JSON", 400)
			return
		}
		input.Auth = r.Header.Get("Authorization")
		calls <- input
		goalResponse(w, model.Chat, "Received", nil, true)
	}))
	t.Cleanup(server.Close)
	root := temporaryGitRepository(t)
	other := t.TempDir()
	home := t.TempDir()
	core := openRetentionHost(t, home)
	ctx := t.Context()
	provider := model.Provider{ID: "chat", Name: "Global", BaseURL: server.URL, Protocol: model.Chat, Models: []model.Model{{ID: "base"}}, APIKey: "only-in-global"}
	if err := core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}}); err != nil {
		t.Fatal(err)
	}
	configure := func(dir, name string) {
		t.Helper()
		path := filepath.Join(dir, ".gcode")
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		put := func(file string, data any) {
			t.Helper()
			raw, err := json.Marshal(data)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(path, file), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
		project := provider
		project.Name, project.APIKey, project.Models = name, "", []model.Model{{ID: name, ReasoningLevels: []string{"low"}}}
		put("settings.json", map[string]any{"general": map[string]string{"threadNamingModel": "first-message"}})
		put("models.json", []model.Provider{project})
		put("credentials.json", map[string]any{"providers": map[string]any{"chat": map[string]any{"protocol": model.Chat, "baseUrl": server.URL, "key": "only-in-" + name}}})
	}
	for i, path := range []string{root, other} {
		configure(path, []string{"alpha", "beta"}[i])
		if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: path}}); err != nil {
			t.Fatal(err)
		}
	}
	check := func() contracts.Snapshot {
		t.Helper()
		state := waitForProjectFiles(t, core)
		data, err := json.Marshal(state)
		if err != nil || bytes.Contains(data, []byte("only-in-")) {
			t.Fatalf("credentials in snapshot: %v", err)
		}
		if len(state.Models) != 1 || state.Models[0].ID != "chat/base" {
			t.Fatal("global models replaced")
		}
		for i, name := range []string{"alpha", "beta"} {
			p := state.Projects[i]
			rows := state.ChoicesFor(p.ID)
			if len(rows.Models) != 1 || rows.Models[0].ID != "chat/"+name || rows.Providers[0].Name != name || rows.Models[0].ReasoningLevels[0] != "Low" {
				t.Fatalf("choices for %s: %+v", name, rows)
			}
			rows.Models[0].ReasoningLevels[0] = "edited-client-copy"
		}
		return state
	}
	check()
	state := check()
	for i, name := range []string{"alpha", "beta"} {
		input := contracts.SendMessage{ProjectID: state.Projects[i].ID, Text: "Read repository", RequestID: "check-" + name}
		if i == 0 {
			input.Checkout = &contracts.CheckoutPlan{Kind: contracts.CheckoutNew, Base: "main"}
		}
		if err := core.SendMessage(ctx, input); err != nil {
			t.Fatal(err)
		}
		snapshot, err := core.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		session := snapshot.Sessions[0]
		if session.ModelID != "chat/"+name || i == 0 && session.CWD == root {
			t.Fatal("model or worktree selection lost", session.ModelID)
		}
		settled := waitIdle(t, core, session.ID)
		if settled.Sessions[0].LastOutcome != "completed" {
			t.Fatal(settled.Runs)
		}
		select {
		case call := <-calls:
			if call.Model != name || call.Auth != "Bearer only-in-"+name {
				t.Errorf("wrong project route for %s", name)
			}
		default:
			t.Fatal("no request received")
		}
	}
	if len(calls) != 0 {
		t.Fatal("unexpected title request despite project settings")
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openRetentionHost(t, home)
	state = check()
	path := filepath.Join(root, ".gcode", "models.json")
	if err := os.WriteFile(path, []byte("["), 0600); err != nil {
		t.Fatal(err)
	}
	refresh := func() contracts.ModelChoices {
		t.Helper()
		id := state.Projects[0].ID
		if err := core.RefreshModelCatalog(ctx, contracts.RefreshModelCatalog{ProjectID: id}); err != nil {
			t.Fatal(err)
		}
		snapshot, err := core.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return snapshot.ChoicesFor(id)
	}
	if rows := refresh(); rows.Error == "" || len(rows.Models) != 0 {
		t.Fatal("bad project fell back to global settings")
	}
	configure(root, "updated")
	if rows := refresh(); rows.Error != "" || len(rows.Models) != 1 || rows.Models[0].ID != "chat/updated" {
		t.Fatalf("stale project models: %+v", rows)
	}
}

func TestGlobalProviderChangeReloadsProjectScopes(t *testing.T) {
	ctx := t.Context()
	core := openStoredCore(t, t.TempDir())
	defer core.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	provider := model.Provider{ID: "main", Name: "Main", Protocol: model.Chat, BaseURL: "https://example.test", Models: []model.Model{{ID: "a"}}}
	must(core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}}))
	dir := t.TempDir()
	must(core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: dir}}))
	state := waitForProjectFiles(t, core)
	id := state.Projects[0].ID
	if state.Projects[0].ModelChoices != nil {
		t.Fatal("project should initially inherit")
	}
	raw, err := json.Marshal([]model.Provider{provider})
	must(err)
	path := filepath.Join(dir, ".gcode", "models.json")
	must(os.MkdirAll(filepath.Dir(path), 0700))
	must(os.WriteFile(path, raw, 0600))
	update := func(global, want string, explicit bool) {
		t.Helper()
		provider.Models = []model.Model{{ID: global}}
		must(core.SaveProvider(ctx, contracts.SaveProvider{Version: testProviderVersion(t, core, "main"), Provider: &contracts.ProviderInput{Provider: provider}}))
		state, err := core.Snapshot(ctx)
		must(err)
		choices := state.ChoicesFor(id)
		if (state.Projects[0].ModelChoices != nil) != explicit || len(choices.Models) != 1 || choices.Models[0].ID != want {
			t.Fatalf("global %q: project choices %+v, want %q (explicit=%v)", global, choices, want, explicit)
		}
	}
	update("b", "main/a", true)
	update("a", "main/a", true)
	update("c", "main/a", true)
	must(os.Remove(path))
	update("d", "main/d", false)
}

func TestProjectAtHomeUsesOnlyGlobalConfiguration(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	core := openStoredCore(t, home)
	defer core.Close()
	settings := currentSettings(t, core)
	settings.General.ThreadNamingModel = "first-message"
	if err := core.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	provider := model.Provider{ID: "main", Name: "Global", BaseURL: "https://provider.example/v1", Protocol: model.Chat, Models: []model.Model{{ID: "base"}}}
	if err := core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}}); err != nil {
		t.Fatal(err)
	}
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: home}}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil || len(state.Projects) != 1 {
		t.Fatalf("create home project: %v", err)
	}
	p := state.Projects[0]
	choices := state.ChoicesFor(p.ID)
	if p.ModelChoices != nil || len(choices.Models) != 1 || choices.Models[0].ID != "main/base" {
		t.Errorf("project read global settings as overrides: %+v", p.ModelChoices)
	}
	if err := core.EditResource(ctx, contracts.EditResource{Action: contracts.ToggleMCPProject, Path: home, Enabled: true}); err == nil {
		t.Error("global MCP configuration accepted as a project override")
	}
}
