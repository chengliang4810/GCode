//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopLocalGlobalSkillSettings(t *testing.T) {
	binary, artifacts := testPaths(t)
	home := t.TempDir()
	env := []string{"HOME=" + home, "USERPROFILE=" + home}
	skill := filepath.Join(home, ".agents", "skills", "fixture-review", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(skill), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skill, []byte("---\nname: fixture-review\n---\nReview the fixture."), 0600); err != nil {
		t.Fatal(err)
	}

	data := filepath.Join(artifacts, "data")
	app := startAppWithEnv(t, binary, artifacts, "first", data, "Compact mode", env, "--local", "--appearance", "dark", "--width", "900", "--height", "650")
	app.act("settings-nav-Skills", "press", "")
	const master = "global-skills-enabled"
	item := app.awaitKeyPrefix("global-skill-enabled-")
	app.waitChecked(master, true)
	app.waitChecked(item, true)
	app.capture("global-skills")
	app.act(item, "press", "")
	app.waitChecked(item, false)
	app.act(master, "press", "")
	app.waitChecked(master, false)
	// stop kills the test process; the switch is optimistic until the host commits.
	app.await("host persists both skill preferences", func() error {
		raw, err := os.ReadFile(filepath.Join(data, "user-resources.json"))
		if err != nil {
			return err
		}
		var saved struct {
			Disabled bool            `json:"globalSkillsDisabled"`
			Items    map[string]bool `json:"disabledGlobalSkills"`
		}
		if err := json.Unmarshal(raw, &saved); err != nil {
			return err
		}
		if !saved.Disabled || !saved.Items[strings.TrimPrefix(item, "global-skill-enabled-")] {
			return fmt.Errorf("global skill preferences are not committed yet")
		}
		return nil
	})
	app.stop()

	reopened := startAppWithEnv(t, binary, artifacts, "reopened", data, "Compact mode", env, "--local", "--appearance", "light")
	reopened.act("settings-nav-Skills", "press", "")
	reopened.waitChecked(master, false)
	reopened.act(master, "press", "")
	reopened.waitChecked(master, true)
	reopened.waitChecked(item, false)
	reopened.act(item, "press", "")
	reopened.waitChecked(item, true)
	reopened.capture("global-skills-reenabled")
	reopened.stop()
}
