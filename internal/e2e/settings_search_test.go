//go:build e2e

package e2e

import (
	"fmt"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

func TestDesktopLocalSearchCredentials(t *testing.T) {
	binary, artifacts := testPaths(t)
	data := filepath.Join(artifacts, "data")
	const endpoint = "https://search.example"
	const token = "search-test-16"
	const header = "hook-test-38"
	core := openProfile(t, data)
	settings := executionSettings(t, core)
	settings.Appearance.ReduceMotion = true
	settings.Hooks = []contracts.HookRule{{ID: "test", Name: "HTTP check", Type: "http", Event: contracts.HookUserPromptSubmit, URL: "https://hook.example/test", Headers: map[string]string{"X-Key": header}}}
	execute(t, core, contracts.UpdateSettings{Settings: &settings})
	closeProfile(t, core)
	app := startApp(t, binary, artifacts, "light", data, "--local", "--language", "en", "--appearance", "light", "--width", "1200", "--height", "820")
	app.waitChecked("Web search", false)
	app.act("web-search-edit", "press", "")
	app.act("web-search-endpoint", "setValue", endpoint+"/search")
	app.act("editor-save", "press", "")
	app.await("refuse search path", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		if !activityTreeContains(tree, "HTTP or HTTPS origin required") {
			return fmt.Errorf("missing endpoint validation")
		}
		return nil
	})
	app.act("web-search-endpoint", "setValue", endpoint)
	app.await("dismiss stale validation", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		if activityTreeContains(tree, "HTTP or HTTPS origin required") {
			return fmt.Errorf("stale endpoint validation")
		}
		return nil
	})
	app.act("web-search-token", "setValue", token)
	app.capture("edit-search")
	app.act("editor-save", "press", "")
	app.waitKey("web-search-edit")
	app.act("Web search", "press", "")
	check := func(tk, h string) {
		t.Helper()
		app.await("credential storage", func() error {
			settings, err := readSavedSettings(data)
			if err != nil {
				return err
			}
			search := settings.General.WebSearch
			if !search.Enabled || search.Endpoint != endpoint || search.Token != "" || search.HasToken || len(settings.Hooks) != 1 || settings.Hooks[0].HasHeaders || len(settings.Hooks[0].Headers) != 0 {
				return fmt.Errorf("settings do not match the public configuration")
			}
			var secrets struct {
				WebSearch struct{ Token, Endpoint string }
				Hooks     map[string]struct{ Headers map[string]string }
			}
			if err := readProfileFile(data, "credentials.json", &secrets); err != nil {
				return err
			}
			if secrets.WebSearch.Token != tk || tk != "" && secrets.WebSearch.Endpoint != endpoint || secrets.Hooks["test"].Headers["X-Key"] != h {
				return fmt.Errorf("saved credentials do not match")
			}
			return nil
		})
	}
	check(token, header)
	app.capture("search-enabled")
	app.stop()
	app = startApp(t, binary, artifacts, "dark", data, "--local", "--language", "zh-CN", "--appearance", "dark", "--width", "900", "--height", "600")
	app.waitChecked("Web search", true)
	app.act("web-search-edit", "press", "")
	if app.waitKey("web-search-token").Value != "" || app.waitKey("web-search-endpoint").Value != endpoint {
		t.Fatal("unexpected token field or endpoint")
	}
	app.waitChecked("web-search-clear-token", false)
	app.capture("saved-search")
	app.act("editor-save", "press", "")
	app.waitKey("web-search-edit")
	check(token, header)
	app.act("settings-nav-Hooks", "press", "")
	app.pressLabel(i18n.In("zh-CN", "Edit") + " HTTP check")
	if app.waitKey("hook-headers").Value != "" {
		t.Fatal("saved headers were sent to the editor")
	}
	app.act("hook-name", "setValue", "HTTP renamed")
	app.act("editor-save", "press", "")
	app.waitKey("resource-search-Hooks")
	check(token, header)
	app.pressLabel(i18n.In("zh-CN", "Edit") + " HTTP renamed")
	app.act("hook-headers", "setValue", "{}")
	app.act("editor-save", "press", "")
	app.waitKey("resource-search-Hooks")
	check(token, "")
	app.act("settings-nav-General", "press", "")
	app.act("web-search-edit", "press", "")
	app.act("web-search-clear-token", "press", "")
	app.act("editor-save", "press", "")
	app.waitKey("web-search-edit")
	check("", "")
	app.stop()
}
