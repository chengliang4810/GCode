package engine

import (
	"strings"
	"testing"

	"gcode/internal/plugins"
)

func TestPluginInstructionsEnterPromptWithoutSensitiveConfig(t *testing.T) {
	root := t.TempDir()
	writePluginFile(t, root, ".claude-plugin/plugin.json", `{
		"name":"fixture", "instructions":["./policy.md","./private.md"],
		"userConfig":{"private":{"type":"string","sensitive":true},"mode":{"type":"string"}}
	}`)
	writePluginFile(t, root, "policy.md", "Review selected files with mode ${user_config.mode}.")
	writePluginFile(t, root, "private.md", "This must stay out of prompts: ${user_config.private}.")
	bundle, err := plugins.LoadInstallation(plugins.Installation{ID: "fixture@local", Path: root, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]map[string]string{"fixture@local": {"private": "fixture-private-marker", "mode": "check"}}
	resources, err := buildRuntimeResources(t.TempDir(), t.TempDir(), t.TempDir(), "fixture", []plugins.Bundle{bundle}, values, nil)
	if err != nil {
		t.Fatal(err)
	}
	prompt := resources.instructions()
	if !strings.Contains(prompt, "Plugin instructions (fixture:policy)\nReview selected files with mode check.") ||
		!strings.Contains(prompt, "cannot enter model content") || strings.Contains(prompt, "fixture-private-marker") ||
		strings.Contains(prompt, "This must stay out of prompts") {
		t.Fatalf("unexpected plugin instruction projection: %s", prompt)
	}
}
