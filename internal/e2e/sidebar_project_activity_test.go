//go:build e2e

package e2e

import (
	"fmt"
	"gcode/internal/contracts"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDesktopLocalCollapsedProjectActivity(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := filepath.Join(artifacts, "data")
			core := openProfile(t, data)
			started := make(chan struct{}, 1)
			stop := make(chan struct{})
			service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "text/event-stream")
				w.(http.Flusher).Flush()
				select {
				case started <- struct{}{}:
				default:
				}
				select {
				case <-r.Context().Done():
				case <-stop:
				}
			}))
			t.Cleanup(func() { close(stop); service.Close() })
			configureChat(t, core, service.URL)
			execute(t, core, contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Workspace"}})
			projectID := snapshot(t, core).Projects[0].ID
			execute(t, core, contracts.Command{Kind: "session.create", ProjectID: projectID, Name: "Active conversation"})
			id := snapshot(t, core).Sessions[0].ID
			closeProfile(t, core)
			app := startApp(t, binary, artifacts, "project-activity", data, "--local", "--appearance", appearance, "--width", "900")
			app.act("back-to-conversations", "press", "")
			app.act("sidebar-session:"+id, "press", "")
			app.act("input", "setValue", "Start processing.")
			app.act("send", "press", "")
			select {
			case <-started:
			case <-time.After(stateTimeout):
				t.Fatal("model request did not start")
			}
			app.act("sidebar-project:"+projectID, "press", "")
			app.await("collapsed project reports running", func() error {
				node := app.waitKey("sidebar-project:" + projectID)
				if !strings.Contains(node.Label, "Running") {
					return fmt.Errorf("project label=%q", node.Label)
				}
				return nil
			})
			app.capture("collapsed-project-running")
			app.act("sidebar-project:"+projectID, "press", "")
			app.await("expanded project hides aggregate activity", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if node, err := tree.findKey("sidebar-project:" + projectID); err == nil && strings.Contains(node.Label, "Running") {
					return fmt.Errorf("aggregate indicator remains after expansion")
				}
				return nil
			})
		})
	}
}
