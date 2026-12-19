//go:build e2e

package e2e

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestDesktopLocalConcurrencyInputSavesWhenChangingPages(t *testing.T) {
	binary, artifacts := testPaths(t)
	data := filepath.Join(artifacts, "profile")
	const key = "subagent-concurrency-input"
	app := startAppReady(t, binary, artifacts, "concurrency", data, key, "--local", "--route", "settings/General",
		"--appearance", "dark", "--language", "en", "--width", "900", "--height", "700")
	app.act(key, "scrollIntoView", "")
	app.act(key, "focus", "")
	app.act(key, "setValue", "4")
	app.await("concurrency editor holds focus and contains the edit", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		input, err := tree.findKey(key)
		if err != nil || tree.Focus != input.ID || input.Value != "4" {
			return fmt.Errorf("concurrency editor is not ready: focused=%t value=%q err=%v", tree.Focus == input.ID, input.Value, err)
		}
		return nil
	})
	if err := app.client.call("idle", map[string]int{"timeout": 1000}, nil); err != nil {
		t.Fatal(err)
	}
	app.capture("edited")
	app.act("settings-nav-Appearance", "press", "")
	app.waitKey("conversation-width")
	app.act("settings-nav-General", "press", "")
	app.act(key, "scrollIntoView", "")
	app.capture("reopened")
	app.await("subagent limit direct edit survived page changes", func() error {
		state, err := readCommittedSnapshot(data)
		if err != nil {
			return err
		}
		if got := state.Settings.General.SubagentConcurrencyLimit(); got != 4 {
			return fmt.Errorf("saved concurrency = %d, want 4", got)
		}
		return nil
	})
}
