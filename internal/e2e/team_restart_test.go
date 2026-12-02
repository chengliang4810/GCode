//go:build e2e

package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestDesktopLocalTeamManualResume(t *testing.T) {
	binary, artifacts := testPaths(t)
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			var calls atomic.Int32
			held := make(chan struct{})
			release := sync.OnceFunc(func() { close(held) })
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = readRequestBody(r)
				n := calls.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				if n > 1 {
					select {
					case <-r.Context().Done():
						return
					case <-held:
					}
				}
				text := "Ready to collaborate"
				if n > 1 {
					text = "Team work resumed"
				}
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", text)
			}))
			defer server.Close()
			defer release()
			data := filepath.Join(artifacts, theme, "team-data")
			store, err := storage.Open(storage.Options{Directory: data})
			if err != nil {
				t.Fatal(err)
			}
			core, err := openExecutionFixture(t, engine.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			if err := core.Execute(t.Context(), contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{
				ID: "team-fixture", Name: "Team fixture", Protocol: model.Chat, BaseURL: server.URL,
				Models: []model.Model{{ID: "model"}},
			}}}); err != nil {
				t.Fatal(err)
			}
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}
			language := "en"
			if theme == "dark" {
				language = "zh-CN"
			}
			args := []string{"--local", "--appearance", theme, "--language", language, "--width", "900", "--height", "760"}
			app := startApp(t, binary, artifacts, theme+"-before", data, args...)
			app.act("back-to-conversations", "press", "")
			app.act("input", "setValue", "Review the login tests")
			app.act("send", "press", "")
			session := app.awaitKeyPrefix("sidebar-session:")
			app.act("team-setup-open", "press", "")
			app.act("team-name", "setValue", "Login team")
			app.act("team-goal", "setValue", "Review the login tests")
			app.act("team-setup-create", "press", "")
			app.await("the team lead starts executing", func() error {
				if calls.Load() < 2 {
					return fmt.Errorf("team lead has not started")
				}
				return nil
			})
			app.awaitKeyPrefix("team-card-details:")
			app.stop()
			release()
			before := calls.Load()

			restarted := startApp(t, binary, artifacts, theme+"-after", data, args...)
			restarted.act("back-to-conversations", "press", "")
			restarted.act(session, "press", "")
			resume := restarted.awaitKeyPrefix("team-card-resume:")
			if calls.Load() != before {
				t.Fatalf("host restarted the team before the user clicked Continue: %d -> %d calls", before, calls.Load())
			}
			restarted.capture("team-paused-after-restart")
			restarted.act(resume, "press", "")
			restarted.await("the single Continue button restarts the team", func() error {
				if calls.Load() <= before {
					return fmt.Errorf("team did not resume")
				}
				return nil
			})
			restarted.act("input", "setValue", "Unsent draft")
			restarted.act(restarted.awaitKeyPrefix("team-card-details:"), "press", "")
			workspace := restarted.awaitKeyPrefix("team-workspace:")
			restarted.await("the narrow-window team pane finishes expanding", func() error {
				tree, err := restarted.client.tree()
				if err != nil {
					return err
				}
				node, err := tree.findKey(workspace)
				if err != nil {
					return err
				}
				if node.Bounds.Width < 500 || node.Bounds.X > 280 || node.Bounds.X+node.Bounds.Width > 905 {
					return fmt.Errorf("team pane does not fit the window: X=%.0f, width=%.0f", node.Bounds.X, node.Bounds.Width)
				}
				for _, node := range tree.Nodes {
					if strings.Contains(node.Label, "Login team") {
						return nil
					}
				}
				return fmt.Errorf("the team name is missing")
			})
			restarted.capture("team-details")
			restarted.act(restarted.awaitKeyPrefix("workspace-close:team:"), "press", "")
			restarted.await("the draft survives the team workspace", func() error {
				tree, err := restarted.client.tree()
				if err != nil {
					return err
				}
				node, err := tree.findKey("input")
				if err != nil {
					return err
				}
				if node.Value != "Unsent draft" {
					return fmt.Errorf("draft = %q", node.Value)
				}
				return nil
			})
		})
	}
}
