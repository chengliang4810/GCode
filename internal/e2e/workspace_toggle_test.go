//go:build e2e

package e2e

import (
	"fmt"
	"gcode/internal/contracts"
	"path/filepath"
	"testing"
)

func TestDesktopWorkspaceToggleSemantics(t *testing.T) {
	for _, scene := range []struct {
		name, language, appearance, expand, collapse string
	}{
		{"english-light", "en", "light", "Expand workspace", "Collapse workspace"},
		{"chinese-dark", "zh-CN", "dark", "展开工作区", "收起工作区"},
	} {
		t.Run(scene.name, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := filepath.Join(artifacts, "data")
			core := openProfile(t, data)
			execute(t, core, contracts.Command{Kind: "session.create", Name: "Workspace"})
			id := snapshot(t, core).Sessions[0].ID
			closeProfile(t, core)
			app := startApp(t, binary, artifacts, "workspace-toggle", data, "--local",
				"--language", scene.language, "--appearance", scene.appearance)
			app.act("back-to-conversations", "press", "")
			app.act("sidebar-session:"+id, "press", "")
			app.act("titlebar-right-pane", "press", "")
			const key = "expand-workspace"
			check := func(expected string) error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				node, err := tree.findKey(key)
				if err != nil {
					return err
				}
				if node.Role != "button" || node.Label != expected {
					return fmt.Errorf("workspace toggle = %s %q, want button %q", node.Role, node.Label, expected)
				}
				return nil
			}
			app.await("Workspace toggle offers to expand", func() error { return check(scene.expand) })
			app.capture("split")
			app.act(key, "press", "")
			app.capture("expanded")
			app.await("Expanded workspace toggle offers to collapse", func() error { return check(scene.collapse) })
			app.act(key, "press", "")
			app.await("Workspace toggle offers to expand again", func() error { return check(scene.expand) })
			app.capture("restored")
		})
	}
}
