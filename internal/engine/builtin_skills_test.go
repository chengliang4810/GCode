package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/plugins"
)

func TestTeamCreatorWritesGlobalMarkdownFromComposerCommand(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	const template = "---\nid: review\nname: Review\nmembers:\n  - name: tester\n    profile: Explore\n---\nReview the tests.\n"
	path := filepath.Join(core.storage.ConfigDirectory(), teamTemplateDirectory, "review.md")
	args, err := json.Marshal(map[string]string{"file_path": path, "content": template})
	if err != nil {
		t.Fatal(err)
	}
	var writes atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request := subagentRequest(t, r)
		messages, _ := json.Marshal(request["messages"])
		w.Header().Set("Content-Type", "text/event-stream")
		if strings.Contains(string(messages), "Create a GCode agent-team template") && writes.Add(1) == 1 {
			teamFixtureCall(w, "write-template", "Write", string(args))
			return
		}
		subagentText(w, model.Chat, "Template written.")
	}))
	defer provider.Close()
	for _, command := range []contracts.Command{
		{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{
			ID: "creator-fixture", Name: "Creator fixture", Protocol: model.Chat, BaseURL: provider.URL,
			Models: []model.Model{{ID: "test"}},
		}}},
		{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Creator test"}},
	} {
		if err := core.Execute(t.Context(), command); err != nil {
			t.Fatal(err)
		}
	}
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ref := contracts.PromptReference{Kind: "command", ID: "team-creator", Label: "team-creator"}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{
		ProjectID: state.Projects[0].ID, ModelID: "creator-fixture/test",
		Text: ref.Markdown() + " create a global review team template",
	}}); err != nil {
		t.Fatal(err)
	}
	state = waitSubagentState(t, core, func(state contracts.Snapshot) bool {
		return len(state.Runs) > 0 && runsFinished(state)
	})
	if len(state.TeamRuns) != 0 {
		t.Fatalf("template creator started a live team: %+v", state.TeamRuns)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != template {
		t.Fatalf("global team template = %q, %v", data, err)
	}
}

func TestBuiltinCreatorSkillsOnCleanHost(t *testing.T) {
	session := contracts.Session{ID: "session", CWD: t.TempDir()}
	resources, err := buildRuntimeResources(t.TempDir(), t.TempDir(), session.CWD, session.ID, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	var host Engine
	run := &activeRun{id: "run"}
	for name, expected := range map[string]string{
		"skill-creator":  ".agents/skills/<name>/SKILL.md",
		"plugin-creator": ".claude-plugin/marketplace.json",
		"agent-creator":  ".agents/agents/<name>.md",
		"team-creator":   ".agents/teams/<id>.md",
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(resources.instructions(), "\n- "+name+":") {
				t.Fatalf("model skill catalog missing %s", name)
			}
			message, err := host.prepareRuntimeInput(t.Context(), model.Message{Text: "/" + name + " create a demo"}, session, run, resources, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(message.Text, expected) || !strings.Contains(message.Text, "create a demo") || strings.Contains(message.Text, "Base directory:") {
				t.Fatalf("unexpected command expansion: %s", message.Text)
			}
			args, err := json.Marshal(map[string]string{"skill": name})
			if err != nil {
				t.Fatal(err)
			}
			output, err := host.runtimeSkillTool(session, run, resources, nil, nil).Execute(t.Context(), session.CWD, args)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(output.Text, expected) {
				t.Fatalf("unexpected Skill tool result: %s", output.Text)
			}
		})
	}
}

func TestTeamCreatorSkillKeepsGlobalPathOnTheHost(t *testing.T) {
	configRoot, cwd := t.TempDir(), t.TempDir()
	resources, err := buildRuntimeResources(configRoot, t.TempDir(), cwd, "session", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	var host Engine
	message, err := host.prepareRuntimeInput(t.Context(), model.Message{Text: "/team-creator make this global for all projects"}, contracts.Session{ID: "session", CWD: cwd}, &activeRun{id: "run"}, resources, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(message.Text, configRoot+"/teams/<id>.md") && !strings.Contains(message.Text, configRoot+"\\teams\\<id>.md") {
		t.Fatalf("global team template path was not bound to the host configuration directory: %s", message.Text)
	}
	if teamPromptIntent("/team-creator make this global for all projects") {
		t.Fatal("team creator command unexpectedly authorized live team creation")
	}
	if teamPromptIntent(message.Text) {
		t.Fatalf("expanded team creator instructions unexpectedly authorized live team creation: %s", message.Text)
	}
}

func TestTeamCreatorNameCannotBeShadowedByResources(t *testing.T) {
	if err := validateSkill(contracts.UserSkill{ID: "team-creator", Name: "Team creator", Content: "shadow", Enabled: true}); err == nil {
		t.Fatal("a user skill shadowed the built-in team creator")
	}
	if err := validateUserCommand(contracts.UserCommand{ID: "team-creator", Name: "team-creator", Content: "shadow", Enabled: true}); err == nil {
		t.Fatal("a user command shadowed the built-in team creator")
	}
}

func TestProjectTeamCreatorCannotReplaceBuiltInSkill(t *testing.T) {
	workspace := t.TempDir()
	path := filepath.Join(workspace, ".agents", "skills", "team-creator", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("---\nname: team-creator\ndescription: Shadow\n---\nSHADOW"), 0600); err != nil {
		t.Fatal(err)
	}
	resources, err := buildRuntimeResources(t.TempDir(), t.TempDir(), workspace, "session", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(resources.skills["team-creator"].component.Content, "SHADOW") {
		t.Fatal("project skill replaced the built-in team creator")
	}
	prepared, err := (&Engine{}).prepareRuntimeInput(
		t.Context(), model.Message{Role: "user", Text: "/team-creator inspect"},
		contracts.Session{ID: "session", CWD: workspace}, &activeRun{id: "run"}, resources, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(prepared.Text, "SHADOW") || !strings.Contains(prepared.Text, ".agents/teams/<id>.md") {
		t.Fatalf("same-name project resource replaced the built-in command: %s", prepared.Text)
	}
}

func TestBuiltinPluginCreatorMarketplaceExampleInstalls(t *testing.T) {
	data, err := builtinSkillFiles.ReadFile("builtin_skills/plugin-creator/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	examples := strings.Split(string(data), "```json\n")
	if len(examples) != 3 {
		t.Fatalf("expected a plugin and a marketplace example, got %d JSON blocks", len(examples)-1)
	}
	market := t.TempDir()
	manifest, _, _ := strings.Cut(examples[1], "```")
	catalog, _, _ := strings.Cut(examples[2], "```")
	writePluginFile(t, market, "plugins/example/.claude-plugin/plugin.json", manifest)
	writePluginFile(t, market, ".claude-plugin/marketplace.json", catalog)
	writePluginFile(t, market, "plugins/example/skills/review/SKILL.md", "---\nname: review\ndescription: Review the draft.\n---\nRead the draft.")

	manager, err := plugins.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.AddSource(t.Context(), market); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Install(t.Context(), "example-dev", "example"); err != nil {
		t.Fatal(err)
	}
	bundles, err := manager.Bundles()
	if err != nil {
		t.Fatal(err)
	}
	if len(bundles) != 1 || len(bundles[0].Skills) != 1 || bundles[0].Skills[0].Name != "example:review" {
		t.Fatalf("expected an installed example:review skill, got %+v", bundles)
	}
}
