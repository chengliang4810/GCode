//go:build e2e

package e2e

import (
	"gcode/internal/contracts"
	"math"
	"path/filepath"
	"testing"
)

func TestDesktopLocalSidebarAlignment(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := filepath.Join(artifacts, "data")
			core := openProfile(t, data)
			execute(t, core, contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Workspace"}})
			projectID := snapshot(t, core).Projects[0].ID
			execute(t, core, contracts.Command{Kind: "session.create", ProjectID: projectID, Name: "Project conversation"})
			nestedID := snapshot(t, core).Sessions[0].ID
			execute(t, core, contracts.Command{Kind: "session.create", Name: "Pinned conversation"})
			pinnedID := snapshot(t, core).Sessions[0].ID
			pin := true
			execute(t, core, contracts.Command{Kind: "session.update", Session: &contracts.SessionUpdate{ID: pinnedID, Pinned: &pin}})
			execute(t, core, contracts.Command{Kind: "session.create", Name: "Conversation"})
			independentID := snapshot(t, core).Sessions[0].ID
			closeProfile(t, core)
			app := startApp(t, binary, artifacts, "sidebar-alignment", data, "--local", "--appearance", appearance, "--width", "900")
			app.act("back-to-conversations", "press", "")
			navigation := app.waitKey("sidebar-new-conversation")
			// Project rows put their padding on the container and inset the
			// toggle button inside it, while conversation rows pad the button
			// itself. Compare one level per row type: the row container against
			// the session button.
			for _, key := range []string{"group:pinned:toggle", "section:projects:toggle", "section:conversations:toggle", "sidebar-project-row:" + projectID, "sidebar-session:" + pinnedID, "sidebar-session:" + nestedID, "sidebar-session:" + independentID} {
				node := app.waitKey(key)
				if math.Abs(node.Bounds.X-navigation.Bounds.X) > 0.5 {
					t.Fatalf("%s left=%g, navigation left=%g", key, node.Bounds.X, navigation.Bounds.X)
				}
			}
			app.capture("shared-left-rail")
		})
	}
}
