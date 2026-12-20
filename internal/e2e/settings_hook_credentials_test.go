//go:build e2e

package e2e

import (
	"fmt"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

func TestDesktopLocalHookCredentials(t *testing.T) {
	binary, artifacts := testPaths(t)
	data := filepath.Join(artifacts, "data")
	const header = "hook-test-38"
	core := openProfile(t, data)
	settings := executionSettings(t, core)
	settings.Appearance.ReduceMotion = true
	settings.Hooks = []contracts.HookRule{{ID: "test", Name: "HTTP check", Type: "http", Event: contracts.HookUserPromptSubmit, URL: "https://hook.example/test", Headers: map[string]string{"X-Key": header}}}
	execute(t, core, contracts.UpdateSettings{Settings: &settings})
	closeProfile(t, core)
	app := startApp(t, binary, artifacts, "light", data, "--local", "--language", "en", "--appearance", "light", "--width", "1200", "--height", "820")
	app.waitKey("settings-nav-Hooks")
	check := func(h string) {
		t.Helper()
		app.await("credential storage", func() error {
			settings, err := readSavedSettings(data)
			if err != nil {
				return err
			}
			if len(settings.Hooks) != 1 || settings.Hooks[0].HasHeaders || len(settings.Hooks[0].Headers) != 0 {
				return fmt.Errorf("settings do not match the public configuration")
			}
			var secrets struct {
				Hooks map[string]struct{ Headers map[string]string }
			}
			if err := readProfileFile(data, "credentials.json", &secrets); err != nil {
				return err
			}
			if secrets.Hooks["test"].Headers["X-Key"] != h {
				return fmt.Errorf("saved credentials do not match")
			}
			return nil
		})
	}
	check(header)
	app.stop()
	app = startApp(t, binary, artifacts, "dark", data, "--local", "--language", "zh-CN", "--appearance", "dark", "--width", "900", "--height", "600")
	app.act("settings-nav-Hooks", "press", "")
	app.pressLabel(i18n.In("zh-CN", "Edit") + " HTTP check")
	if app.waitKey("hook-headers").Value != "" {
		t.Fatal("saved headers were sent to the editor")
	}
	app.act("hook-name", "setValue", "HTTP renamed")
	app.act("editor-save", "press", "")
	app.waitKey("resource-search-Hooks")
	check(header)
	app.pressLabel(i18n.In("zh-CN", "Edit") + " HTTP renamed")
	app.act("hook-headers", "setValue", "{}")
	app.act("editor-save", "press", "")
	app.waitKey("resource-search-Hooks")
	check("")
	app.stop()
}
