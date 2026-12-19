package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

func TestGlobalAgentSettingsControlRuntimeDiscovery(t *testing.T) {
	home, plain, project := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	var configRoot string
	const agentFile = "agents/review.md"
	const agentBody = "GLOBAL_REVIEW_BODY"
	const agentText = "---\nname: shared-review\ndescription: Global reviewer\ntools: [Read]\ndisallowedTools: [Bash]\n---\n" + agentBody
	writeAgentFile(t, project, ".gcode/agents/project-review.md", "---\nname: shared-review\n---\nPROJECT_REVIEW_BODY")

	open := func(seed bool) (*Engine, *storage.Store) {
		t.Helper()
		store, err := storage.Open(storage.Options{Home: home})
		if err != nil {
			t.Fatal(err)
		}
		configRoot = store.ConfigDirectory()
		if seed {
			writeAgentFile(t, configRoot, agentFile, agentText)
			writeAgentFile(t, configRoot, "agents/ignored.txt", "Ignored file")
		}
		core, err := openExecutionFixture(t, Options{Storage: store})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := core.Close(); err != nil {
				t.Error(err)
			}
		})
		return core, store
	}
	core, store := open(true)
	snapshot := func() contracts.GlobalResourceState {
		t.Helper()
		state, err := core.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return state.UserResources.GlobalAgents
	}
	command := func(op contracts.Operation) {
		t.Helper()
		if err := op.Apply(t.Context(), core); err != nil {
			t.Fatal(err)
		}
	}
	assertRuntime := func(cwd, review, second string) map[string]contracts.SubagentProfile {
		t.Helper()
		resources, err := buildRuntimeResources(store.ConfigDirectory(), store.Directory(), cwd, "test", nil)
		if err != nil {
			t.Fatal(err)
		}
		profiles := make(map[string]contracts.SubagentProfile, len(resources.profiles))
		for _, profile := range resources.profiles {
			if _, exists := profiles[profile.ID]; exists {
				t.Fatalf("duplicate runtime agent %q", profile.ID)
			}
			profiles[profile.ID] = profile
		}
		for name, want := range map[string]string{"shared-review": review, "second": second} {
			profile, exists := profiles[name]
			if exists != (want != "") || strings.TrimSpace(profile.Prompt) != want {
				t.Errorf("runtime agent %q in %s = (%q, %t), want %q", name, cwd, profile.Prompt, exists, want)
			}
		}
		return profiles
	}

	initial := snapshot()
	if initial.Disabled || len(initial.Items) != 1 {
		t.Fatalf("initial global agents = %+v", initial)
	}
	item := initial.Items[0]
	if item.ID == "" || item.Disabled || item.Name != "shared-review" || item.Description != "Global reviewer" || item.Path != filepath.Join(configRoot, agentFile) {
		t.Fatalf("discovered global agent = %+v", item)
	}
	encoded, err := json.Marshal(initial)
	if err != nil || strings.Contains(string(encoded), agentBody) {
		t.Fatalf("snapshot includes the agent prompt or failed to encode: %v", err)
	}
	initial.Items[0].Name = "mutated snapshot"
	if got := snapshot().Items[0]; got != item {
		t.Fatalf("snapshot mutation changed host state: %+v", got)
	}
	profile := assertRuntime(plain, agentBody, "")[item.Name]
	if !slices.Equal(profile.Tools, []string{"Read"}) || !slices.Equal(profile.DisallowedTools, []string{"Bash"}) {
		t.Fatalf("global agent runtime tool restrictions = %v / %v", profile.Tools, profile.DisallowedTools)
	}
	assertRuntime(project, "PROJECT_REVIEW_BODY", "")

	if err := core.EditResource(t.Context(), contracts.EditResource{Action: contracts.ToggleGlobalAgent, ID: "unknown"}); err == nil {
		t.Fatal("accepted a toggle for an undiscovered global agent")
	}
	command(contracts.EditResource{Action: contracts.ToggleGlobalAgent, ID: item.ID, Enabled: false})
	assertRuntime(plain, "", "")
	assertRuntime(project, "PROJECT_REVIEW_BODY", "")
	command(contracts.EditResource{Action: contracts.ToggleGlobalAgents, ID: "", Enabled: false})

	const secondFile = "agents/second.md"
	const secondBody = "SECOND_GLOBAL_BODY"
	writeAgentFile(t, configRoot, secondFile, secondBody)
	command(contracts.RefreshResources{Action: contracts.ListResources})
	assertPreferences := func() {
		t.Helper()
		state := snapshot()
		if !state.Disabled || len(state.Items) != 2 || state.Items[0].ID != item.ID || !state.Items[0].Disabled || state.Items[1].Name != "second" || state.Items[1].Disabled {
			t.Fatalf("global agent preferences = %+v", state)
		}
	}
	assertPreferences()
	assertRuntime(plain, "", "")
	assertRuntime(project, "PROJECT_REVIEW_BODY", "")

	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core, store = open(false)
	assertPreferences()
	assertRuntime(plain, "", "")
	command(contracts.EditResource{Action: contracts.ToggleGlobalAgents, ID: "", Enabled: true})
	assertRuntime(plain, "", secondBody)
	command(contracts.EditResource{Action: contracts.ToggleGlobalAgent, ID: item.ID, Enabled: true})
	assertRuntime(plain, agentBody, secondBody)
	assertRuntime(project, "PROJECT_REVIEW_BODY", secondBody)
	if data, err := os.ReadFile(filepath.Join(configRoot, agentFile)); err != nil || string(data) != agentText {
		t.Fatalf("agent preferences modified the original file: %v", err)
	}

	if err := os.Remove(filepath.Join(configRoot, secondFile)); err != nil {
		t.Fatal(err)
	}
	writeAgentFile(t, configRoot, agentFile, strings.Replace(agentText, "Global reviewer", "Updated reviewer", 1))
	command(contracts.RefreshResources{Action: contracts.ListResources})
	if state := snapshot(); state.Disabled || len(state.Items) != 1 || state.Items[0].ID != item.ID || state.Items[0].Description != "Updated reviewer" || state.Items[0].Disabled {
		t.Fatalf("refreshed global agents = %+v", state)
	}
	assertRuntime(plain, agentBody, "")
}

func TestGlobalAgentDiscoveryUsesFixedConfigDirectory(t *testing.T) {
	home, configRoot, project := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeAgentFile(t, home, ".gcode/agents/default.md", "DEFAULT_BODY")
	store, err := storage.Open(storage.Options{Home: home, Directory: configRoot})
	if err != nil {
		t.Fatal(err)
	}
	writeAgentFile(t, configRoot, "agents/custom.md", "CUSTOM_BODY")
	core, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if items := state.UserResources.GlobalAgents.Items; len(items) != 1 || items[0].Name != "custom" {
		t.Fatalf("custom host global agents = %+v", items)
	}
	resources, err := buildRuntimeResources(store.ConfigDirectory(), store.Directory(), project, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(resources.profiles, func(p contracts.SubagentProfile) bool { return p.ID == "custom" }) ||
		slices.ContainsFunc(resources.profiles, func(p contracts.SubagentProfile) bool { return p.ID == "default" }) {
		t.Fatalf("custom host runtime agents = %+v", resources.profiles)
	}
}
