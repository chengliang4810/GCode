//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/model"
	"gcode/internal/storage"
)

// The native app runs a real command through its local core. The local model
// fixture holds the continuation open while the merged header is inspected.
func TestDesktopLocalWorkingToolGroup(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			var calls atomic.Int32
			advance, shutdown := make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				var delta map[string]any
				finish := "stop"
				if calls.Add(1) == 1 {
					delta = map[string]any{"tool_calls": []any{map[string]any{
						"index": 0, "id": "merged-command", "function": map[string]any{
							"name": "Bash", "arguments": `{"command":"printf MERGED_COMMAND_OUTPUT","description":"Inspect command result"}`,
						},
					}}}
					finish = "tool_calls"
				} else {
					select {
					case <-advance:
					case <-shutdown:
						return
					case <-r.Context().Done():
						return
					}
					delta = map[string]any{"content": "MERGED_RUN_FINISHED"}
				}
				payload, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": finish}}})
				fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", payload)
			}))
			defer server.Close()
			defer close(shutdown)
			data := filepath.Join(artifacts, "data")
			store, err := storage.Open(storage.Options{Directory: data})
			if err != nil {
				t.Fatal(err)
			}
			core, err := openExecutionFixture(t, engine.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			defer core.Close()
			snapshot, _ := core.Snapshot(t.Context())
			settings := snapshot.Settings
			settings.General.CompactMode = false
			settings.Appearance.ReduceMotion = true
			for _, command := range []contracts.Command{
				{Kind: "settings.update", Settings: &settings},
				{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{
					ID: "merged", Name: "Local merged fixture", Protocol: model.Chat, BaseURL: server.URL,
					Models: []model.Model{{ID: "test"}},
				}}},
				{Kind: "session.create", Name: "Merged tool group"},
			} {
				if err := core.Execute(t.Context(), command); err != nil {
					t.Fatal(err)
				}
			}
			snapshot, _ = core.Snapshot(t.Context())
			sessionID, modelID := snapshot.Sessions[0].ID, "merged/test"
			if err := core.Execute(t.Context(), contracts.Command{Kind: "session.update", SessionID: sessionID,
				Session: &contracts.SessionUpdate{ID: sessionID, ModelID: &modelID}}); err != nil {
				t.Fatal(err)
			}
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}
			app := startApp(t, binary, artifacts, "merged", data, "--local", "--appearance", appearance,
				"--language", "en", "--width", "900", "--height", "700")
			app.act("back-to-conversations", "press", "")
			app.act("sidebar-session:"+sessionID, "press", "")
			app.waitKey("titlebar-session-info")
			app.act("input", "focus", "")
			app.act("input", "setValue", "Inspect the command result")
			app.await("composer draft is committed", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				input, err := tree.findKey("input")
				if err != nil {
					return err
				}
				if input.Value != "Inspect the command result" {
					return fmt.Errorf("draft=%q", input.Value)
				}
				return nil
			})
			app.act("send", "press", "")
			groupKey := app.awaitKeyPrefix("activity-toggle:")
			app.await("one live status inside the group", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				group, err := tree.findKey(groupKey)
				if err != nil || !strings.Contains(group.Label, "Inspect command result") {
					return fmt.Errorf("group does not show live command description: %+v", group)
				}
				for _, node := range tree.Nodes {
					if node.Role == "group" && strings.HasPrefix(node.Label, "Activity status:") {
						return fmt.Errorf("a standalone status remains alongside the tool group")
					}
				}
				return nil
			})
			app.capture("running-collapsed")
			app.act(groupKey, "press", "")
			itemKey := app.awaitKeyPrefix("activity-item-toggle:")
			item := app.waitKey(itemKey)
			if item.Label != "Inspect command result" {
				t.Fatalf("command item does not use description: %+v", item)
			}
			app.act(itemKey, "press", "")
			app.await("command and real output expand", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if !activityTreeContains(tree, "printf MERGED_COMMAND_OUTPUT") || !activityTreeContains(tree, "MERGED_COMMAND_OUTPUT") {
					return fmt.Errorf("command details missing")
				}
				return nil
			})
			app.capture("running-command-details")
			close(advance)
			app.await("completion restores aggregate header", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				group, err := tree.findKey(groupKey)
				if err != nil || !strings.Contains(group.Label, "Ran 1 command") {
					return fmt.Errorf("aggregate summary not restored: %+v", group)
				}
				if strings.Contains(group.Label, "Activity status:") || !activityTreeContains(tree, "MERGED_RUN_FINISHED") {
					return fmt.Errorf("live status retained or final reply missing")
				}
				return nil
			})
			app.capture("completed-summary")
		})
	}
}
