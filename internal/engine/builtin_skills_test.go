package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/plugins"
)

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
