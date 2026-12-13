package engine

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/plugins"
)

func TestInstalledPluginComponentPreferences(t *testing.T) {
	core, root := resourceCore(t)
	market, cwd := t.TempDir(), t.TempDir()
	writePluginFile(t, market, ".claude-plugin/marketplace.json", `{"name":"fixture","owner":{"name":"Fixture"},"plugins":[{"name":"sample","source":"./sample"}]}`)
	writePluginFile(t, market, "sample/.claude-plugin/plugin.json", `{"name":"sample","instructions":"./rules.md"}`)
	writePluginFile(t, market, "sample/skills/look/SKILL.md", `---
name: look
hooks:
  Stop:
    - hooks:
        - type: command
          command: private-skill-hook-payload
---
expanded-skill-body`)
	writePluginFile(t, market, "sample/commands/check.md", `---
hooks:
  Stop:
    - hooks:
        - type: command
          command: private-command-hook-payload
---
expanded-command-body`)
	writePluginFile(t, market, "sample/agents/helper.md", "expanded-agent-body")
	writePluginFile(t, market, "sample/rules.md", "expanded-instructions-body")
	writePluginFile(t, market, "sample/.mcp.json", `{"catalog":{"command":"private-server-payload","env":{"PLACEHOLDER":"private-env-payload"}}}`)
	writePluginFile(t, market, "sample/hooks/hooks.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"private-root-hook-payload"},{"type":"mcp_tool","server":"catalog","tool":"private-tool-payload"}]}]}}`)
	installRuntimeFixture(t, core, market)

	components := func() []contracts.PluginComponent {
		t.Helper()
		state, err := core.Snapshot(t.Context())
		if err != nil || len(state.Plugins.Installed) != 1 {
			t.Fatalf("installed rows = %d, error = %v", len(state.Plugins.Installed), err)
		}
		return state.Plugins.Installed[0].ManagedComponents
	}
	rows := components()
	if len(rows) != 9 {
		t.Fatalf("component rows = %+v", rows)
	}
	data, err := json.Marshal(rows)
	if err != nil || strings.Contains(string(data), "private-") || strings.Contains(string(data), "expanded-") {
		t.Fatal("managed projection contains raw plugin content")
	}
	find := func(kind, name string) contracts.PluginComponent {
		t.Helper()
		for _, row := range rows {
			if row.Kind == kind && row.Name == name {
				return row
			}
		}
		t.Fatalf("missing %s row %q", kind, name)
		return contracts.PluginComponent{}
	}
	command := find("commands", "sample:check")
	skill := find("skills", "sample:look")
	profile := find("agents", "sample:helper")
	server := find("mcp", "catalog")
	commandHook := find("hooks", "sample:check — Stop 1.1")
	skillHook := find("hooks", "sample:look — Stop 1.1")
	rootHook := find("hooks", "Stop 1.1")
	if rows[0].ID == rows[1].ID || commandHook.ID == skillHook.ID || skillHook.ID == rootHook.ID {
		t.Fatal("different component definitions share a global ID")
	}

	apply := func(kind, id, requestID string, enable bool) {
		t.Helper()
		if err := core.Execute(t.Context(), contracts.Command{Kind: kind, ID: id, RequestID: requestID, Enabled: enable}); err != nil {
			t.Fatal(err)
		}
		state := waitResourceState(t, core, func(state contracts.Snapshot) bool {
			return slices.ContainsFunc(state.Plugins.Operations, func(op contracts.PluginOperation) bool {
				return op.ID == requestID && op.State != "running"
			})
		})
		for _, op := range state.Plugins.Operations {
			if op.ID == requestID && op.State != "completed" {
				t.Fatalf("%s failed: %s", requestID, op.Error)
			}
		}
	}
	toggle := func(row contracts.PluginComponent, requestID string, enabled bool) {
		t.Helper()
		apply("plugins.component.toggle", row.ID, requestID, enabled)
	}
	bundles, err := core.plugins.Bundles()
	if err != nil || len(bundles) != 1 {
		t.Fatalf("parent bundles = %d, error = %v", len(bundles), err)
	}
	verifyResources := func(bundles []plugins.Bundle) runtimeResources {
		t.Helper()
		resources, err := core.prepareRuntimeResources(core.storage.ConfigDirectory(), contracts.Session{CWD: cwd}, bundles, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return resources
	}
	before := verifyResources(bundles)
	if len(before.hooks) != 2 || len(before.mcp) != 1 || len(before.skills[command.Name].hookRules()) != 1 ||
		len(before.skills[skill.Name].hookRules()) != 1 || !strings.Contains(before.instructions(), "expanded-instructions-body") {
		t.Fatal("enabled plugin components are missing from runtime")
	}
	text := model.Message{Text: "/sample:check", SourceText: "/sample:check"}
	checkCommand := func(resources runtimeResources, enabled bool) {
		t.Helper()
		result, err := core.prepareRuntimeInput(t.Context(), text, contracts.Session{CWD: cwd}, &activeRun{}, resources, nil, nil)
		if err != nil || strings.Contains(result.Text, "expanded-command-body") != enabled {
			t.Fatalf("command output = %q, enabled = %v, error = %v", result.Text, enabled, err)
		}
	}
	checkCommand(before, true)
	staleRules := slices.Clone(before.hooks)
	staleRules = append(staleRules, before.skills[command.Name].hookRules()...)
	staleRules = append(staleRules, before.skills[skill.Name].hookRules()...)
	staleRunner, _ := core.runHookRunner(contracts.Session{CWD: cwd}, &activeRun{}, staleRules, hookRuntimeOptions{})
	toggle(commandHook, "disable-command-hook", false)
	toggle(skillHook, "disable-skill-hook", false)
	toggle(rootHook, "disable-root-hook", false)
	toggle(server, "disable-server", false)
	toggle(profile, "disable-agent", false)
	for _, row := range rows {
		if row.Kind == "instructions" {
			toggle(row, "disable-instructions", false)
		}
	}
	after := verifyResources(core.plugins.RefreshRuntimeBundles(bundles))
	if len(after.hooks) != 0 || len(after.mcp) != 0 || len(after.skills[command.Name].hookRules()) != 0 ||
		len(after.skills[skill.Name].hookRules()) != 0 || strings.Contains(after.instructions(), "expanded-instructions-body") {
		t.Fatal("disabled components reached a child reusing the parent's bundles")
	}
	if staleRunner.MatchesInput(agent.HookInput{Event: contracts.HookStop}) {
		t.Fatal("disabled hooks still match an already prepared runner")
	}
	if slices.ContainsFunc(after.profiles, func(item contracts.SubagentProfile) bool { return item.ID == profile.Name }) || core.pluginComponentAvailable(profile.ID) {
		t.Fatal("disabled plugin agent could still be selected")
	}
	checkCommand(after, true)
	toggle(command, "disable-command", false)
	toggle(skill, "disable-skill", false)
	checkCommand(before, false)
	checkCommand(verifyResources(core.plugins.RefreshRuntimeBundles(bundles)), false)

	apply("plugins.disable", "sample@fixture", "disable-plugin", false)
	toggle(skill, "enable-skill-under-disabled-plugin", true)
	if got := core.plugins.RefreshRuntimeBundles(bundles); len(got) != 0 {
		t.Fatal("a component preference bypassed the whole-plugin switch")
	}
	apply("plugins.enable", "sample@fixture", "enable-plugin", true)
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, filepath.Dir(root))
	defer core.Close()
	for _, row := range components() {
		if row.ID == command.ID && !row.Disabled || row.ID == skill.ID && row.Disabled {
			t.Errorf("preference not preserved after re-opening registry: %+v", row)
		}
	}
	fresh, err := core.plugins.Bundles()
	if err != nil {
		t.Fatal(err)
	}
	reopened := verifyResources(fresh)
	checkCommand(reopened, false)
	if _, ok := reopened.skills[skill.Name]; !ok {
		t.Fatal("re-enabled skill absent after restart")
	}
}
