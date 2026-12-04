package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

func TestGlobalSkillSettingsControlRuntimeDiscovery(t *testing.T) {
	home, profile, project := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	const globalPath = ".agents/skills/first/SKILL.md"
	const content = "---\nname: shared-review\ndescription: Review an example\n---\nBODY_ONLY_IN_SKILL"
	writePluginFile(t, home, globalPath, content)
	writePluginFile(t, home, ".claude/skills/claude-home/SKILL.md", "Claude home skill")
	writePluginFile(t, project, ".claude/skills/claude-project/SKILL.md", "Claude project skill")

	open := func() (*Engine, *storage.Store) {
		t.Helper()
		store, err := storage.Open(storage.Options{Home: profile})
		if err != nil {
			t.Fatal(err)
		}
		core, err := openExecutionFixture(t, Options{Storage: store})
		if err != nil {
			t.Fatal(err)
		}
		return core, store
	}
	core, store := open()
	defer core.Close()
	snapshot := func() contracts.GlobalSkillState {
		t.Helper()
		state, err := core.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return state.UserResources.GlobalSkills
	}
	command := func(kind, id string, enabled bool) {
		t.Helper()
		if err := core.Execute(t.Context(), contracts.Command{Kind: kind, ID: id, Enabled: enabled}); err != nil {
			t.Fatal(err)
		}
	}
	assertRuntime := func(cwd string, wantReview, wantSecond bool) {
		t.Helper()
		resources, err := buildRuntimeResources(store.ConfigDirectory(), store.Directory(), cwd, "test", nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, review := resources.skills["shared-review"]
		_, second := resources.skills["second"]
		_, homeClaude := resources.skills["claude-home"]
		_, projectClaude := resources.skills["claude-project"]
		if review != wantReview || second != wantSecond || homeClaude || projectClaude != (cwd == project) {
			t.Fatalf("wrong runtime skills: shared-review=%t second=%t home-Claude=%t project-Claude=%t", review, second, homeClaude, projectClaude)
		}
		if strings.Contains(resources.instructions(), "shared-review: Review an example") != wantReview {
			t.Fatal("model instructions and skill registry disagree")
		}
	}

	initial := snapshot()
	if initial.Disabled || len(initial.Items) != 1 {
		t.Fatalf("initial global skills = %+v", initial)
	}
	skill := initial.Items[0]
	if skill.Disabled || skill.Name != "shared-review" || skill.Description != "Review an example" || skill.Path != filepath.Join(home, globalPath) {
		t.Fatalf("discovered skill = %+v", skill)
	}
	encoded, err := json.Marshal(initial)
	if err != nil || strings.Contains(string(encoded), "BODY_ONLY_IN_SKILL") {
		t.Fatalf("snapshot includes skill body or failed to encode: %v", err)
	}
	assertRuntime(project, true, false)
	writePluginFile(t, home, ".agents/skills/second/SKILL.md", "Second global skill")
	command("resource.refresh", "", false)
	if len(snapshot().Items) != 2 {
		t.Fatal("refresh did not discover the new skill")
	}
	command("resource.global-skill.toggle", skill.ID, false)
	assertRuntime(project, false, true)
	assertRuntime(home, false, true)
	command("resource.global-skills.toggle", "", false)
	assertRuntime(project, false, false)
	assertRuntime(home, false, false)

	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core, store = open()
	defer core.Close()
	if state := snapshot(); !state.Disabled || len(state.Items) != 2 || !state.Items[0].Disabled || state.Items[1].Disabled {
		t.Fatalf("global skill settings did not persist: %+v", state)
	}
	command("resource.global-skills.toggle", "", true)
	assertRuntime(project, false, true)
	command("resource.global-skill.toggle", skill.ID, true)
	assertRuntime(project, true, true)
	if data, err := os.ReadFile(filepath.Join(home, globalPath)); err != nil || string(data) != content {
		t.Fatalf("skill settings modified the original file: %v", err)
	}
}
