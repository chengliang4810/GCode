//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/plugins"
	"gcode/internal/storage"
)

func TestDesktopLocalPluginComponentSettings(t *testing.T) {
	binary, artifacts := testPaths(t)
	market, data := filepath.Join(artifacts, "market"), filepath.Join(artifacts, "data")
	for path, text := range map[string]string{
		".claude-plugin/marketplace.json":    `{"name":"fixture-market","owner":{"name":"Fixture"},"plugins":[{"name":"fixture","source":"./fixture"}]}`,
		"fixture/.claude-plugin/plugin.json": `{"name":"fixture","instructions":"./review.md"}`,
		"fixture/.mcp.json":                  `{"mcpServers":{"review-server":{"type":"http","url":"http://127.0.0.1:1/mcp"}}}`,
		"fixture/skills/look/SKILL.md":       "Look at the fixture.",
		"fixture/commands/check.md":          "Check the fixture.",
		"fixture/agents/helper.md":           "Help review the fixture.",
		"fixture/hooks/hooks.json":           `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"fixture-not-run"}]}]}}`,
		"fixture/review.md":                  "Use the fixture's review policy.",
	} {
		file := filepath.Join(market, path)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	store, err := storage.Open(storage.Options{Directory: data})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	manager, err := plugins.NewManager(filepath.Join(data, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.PutSource(t.Context(), plugins.MarketplaceSource{ID: "fixture-market", Name: "fixture-market", Enabled: true, Source: plugins.Source{Source: "directory", Path: market}}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Refresh(t.Context(), "fixture-market"); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Install(t.Context(), "fixture-market", "fixture"); err != nil {
		t.Fatal(err)
	}

	const id = "fixture@fixture-market"
	const componentKey = "plugin-component-enabled-" + id + "/"
	app := startApp(t, binary, artifacts, "light", data, "--local")
	keys := make(map[string]string)
	sections := []struct{ section, kind string }{
		{"Skills", "skills"}, {"Commands", "commands"}, {"MCP servers", "mcp"},
		{"Hooks", "hooks"}, {"Subagents", "agents"}, {"Personalization", "instructions"},
	}
	for _, entry := range sections {
		app.act("settings-nav-"+entry.section, "press", "")
		key := app.awaitKeyPrefix(componentKey + entry.kind + "/")
		app.waitChecked(key, true)
		keys[entry.kind] = key
	}
	app.act("settings-nav-MCP servers", "press", "")
	app.act(keys["mcp"], "press", "")
	app.waitChecked(keys["mcp"], false)
	app.capture("plugin-mcp-disabled")
	app.act("settings-nav-Plugins", "press", "")
	app.act("plugin-enabled-"+id, "press", "")
	app.waitChecked("plugin-enabled-"+id, false)
	app.stop()

	restarted := startApp(t, binary, artifacts, "dark", data, "--local", "--language", "zh-CN", "--appearance", "dark", "--width", "900", "--height", "650")
	for _, entry := range sections {
		restarted.act("settings-nav-"+entry.section, "press", "")
		pluginWaitNoKey(restarted, keys[entry.kind])
	}
	pluginWaitNoKey(restarted, "resource-search-Global instructions")
	restarted.capture("hidden-plugin-instructions")
	restarted.act("settings-nav-Plugins", "press", "")
	restarted.act("plugin-enabled-"+id, "press", "")
	restarted.waitChecked("plugin-enabled-"+id, true)
	restarted.act("settings-nav-MCP servers", "press", "")
	restarted.waitChecked(keys["mcp"], false)
	restarted.act(keys["mcp"], "press", "")
	restarted.waitChecked(keys["mcp"], true)
	restarted.act("settings-nav-Personalization", "press", "")
	restarted.waitChecked(keys["instructions"], true)
	restarted.stop()
}
