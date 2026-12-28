//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/storage"
)

func projectConversationRows(t *testing.T) (string, string, string, string, map[string]string) {
	t.Helper()
	binary, artifacts := testPaths(t)
	data, workspace := filepath.Join(artifacts, "data"), filepath.Join(artifacts, "workspace")
	if err := os.MkdirAll(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(storage.Options{Directory: data})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionCore(t, host.Options{Storage: store})
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: workspace}}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(t.Context())
	if err != nil || len(snapshot.Projects) != 1 {
		t.Fatalf("project: %v", err)
	}
	project := snapshot.Projects[0].ID
	for _, name := range []string{"Conversation A", "Conversation B", "Conversation C"} {
		if err := core.CreateSession(t.Context(), contracts.CreateSession{ProjectID: project, Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err = core.Snapshot(t.Context())
	if err != nil || len(snapshot.Sessions) != 3 {
		t.Fatalf("sessions: %v", err)
	}
	ids := map[string]string{}
	for _, session := range snapshot.Sessions {
		ids[session.Title] = session.ID
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}

	return binary, artifacts, data, project, ids
}

func TestDesktopLocalProjectConversationReorder(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts, data, project, ids := projectConversationRows(t)
			width := "1320"
			if appearance == "dark" {
				width = "900"
			}
			args := []string{"--local", "--route", "chat/" + ids["Conversation C"], "--appearance", appearance,
				"--language", "zh-CN", "--width", width, "--height", "700"}
			key := func(title string) string { return "sidebar-session:" + ids[title] }
			app := startAppReady(t, binary, artifacts, "drag", data, key("Conversation A"), args...)
			assertOrder := func(want []string) {
				t.Helper()
				app.await("project conversation order in UI and saved core", func() error {
					tree, err := app.client.tree()
					if err != nil {
						return err
					}
					last := float64(-1)
					for _, title := range want {
						node, err := tree.findKey(key(title))
						if err != nil {
							return err
						}
						if node.Bounds.Y <= last {
							return fmt.Errorf("conversation %s at %g, preceding row at %g", title, node.Bounds.Y, last)
						}
						last = node.Bounds.Y
					}
					state, err := readCommittedSnapshot(data)
					if err != nil {
						return err
					}
					slices.SortStableFunc(state.Sessions, contracts.CompareProjectSessions)
					var titles []string
					for _, session := range state.Sessions {
						if session.ProjectID == project {
							if session.Pinned {
								return fmt.Errorf("drag pinned %s", session.Title)
							}
							titles = append(titles, session.Title)
						}
					}
					if !slices.Equal(titles, want) {
						return fmt.Errorf("saved order=%v, want %v", titles, want)
					}
					return nil
				})
			}
			drag := func(source, target string, after bool) {
				t.Helper()
				from, to := app.waitKey(key(source)), app.waitKey(key(target))
				x, y := from.Bounds.X+80, from.Bounds.Y+from.Bounds.Height/2
				targetY := to.Bounds.Y + 3
				if after {
					targetY = to.Bounds.Y + to.Bounds.Height - 3
				}
				for _, event := range []map[string]any{
					{"type": "pointerMove", "x": x, "y": y},
					{"type": "pointerDown", "x": x, "y": y},
					{"type": "pointerMove", "x": x + 12, "y": y},
					{"type": "pointerMove", "x": x, "y": targetY},
					{"type": "pointerUp", "x": x, "y": targetY},
				} {
					if err := app.client.call("input", map[string]any{"events": []map[string]any{event}}, nil); err != nil {
						t.Fatal(err)
					}
				}
			}
			assertOrder([]string{"Conversation C", "Conversation B", "Conversation A"})
			drag("Conversation A", "Conversation C", false)
			assertOrder([]string{"Conversation A", "Conversation C", "Conversation B"})
			app.capture("moved-to-top")
			drag("Conversation A", "Conversation B", true)
			assertOrder([]string{"Conversation C", "Conversation B", "Conversation A"})
			app.capture("moved-to-bottom")
			app.stop()
			app = startAppReady(t, binary, artifacts, "restart", data, key("Conversation A"), args...)
			assertOrder([]string{"Conversation C", "Conversation B", "Conversation A"})
			app.capture("saved-order-after-restart")
		})
	}
}

func TestDesktopLocalSplitConversationReference(t *testing.T) {
	binary, artifacts, data, _, ids := projectConversationRows(t)
	first, second := ids["Conversation A"], ids["Conversation B"]
	args := []string{"--local", "--route", "chat/" + first, "--language", "zh-CN", "--width", "1600", "--height", "880"}
	app := startAppReady(t, binary, artifacts, "split", data, "sidebar-session:"+second, args...)
	app.act("input", "setValue", "保留原稿")
	drag := func(id, target string, fraction float64) {
		t.Helper()
		from, to := app.waitKey("sidebar-session:"+id).Bounds, app.waitKey(target).Bounds
		x, y := from.X+80, from.Y+from.Height/2
		endX, endY := to.X+to.Width*fraction, to.Y+to.Height/2
		for _, event := range []map[string]any{
			{"type": "pointerMove", "x": x, "y": y},
			{"type": "pointerDown", "x": x, "y": y},
			{"type": "pointerMove", "x": x + 12, "y": y},
			{"type": "pointerMove", "x": endX, "y": endY},
			{"type": "pointerUp", "x": endX, "y": endY},
		} {
			if err := app.client.call("input", map[string]any{"events": []map[string]any{event}}, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	drag(second, "chat-transcript-list", .1)
	app.waitKey("pane:" + first + ":input")
	drag(first, "chat-transcript-list", .5)
	ref := contracts.PromptReference{Kind: "session", ID: first, Label: "Conversation A"}
	app.await("both drafts persisted after dropping an open conversation", func() error {
		b, err := os.ReadFile(filepath.Join(data, "desktop-message-drafts.json"))
		if err != nil {
			return err
		}
		var drafts map[string]string
		if err := json.Unmarshal(b, &drafts); err != nil {
			return err
		}
		if drafts[first] != "保留原稿" || drafts[second] != ref.Markdown() {
			return fmt.Errorf("unexpected drafts %v", drafts)
		}
		return nil
	})
	app.captureAfterIdle("split-reference")
	app.stop()
	app = startAppReady(t, binary, artifacts, "restored", data, "pane:"+second+":input", args...)
	if got := app.waitKey("input").Value; got != "保留原稿" {
		t.Fatalf("original draft: %q", got)
	}
	app.act("pane:"+second+":input", "focus", "")
	app.waitKey("pane:" + first + ":input")
	if got := app.waitKey("input").Value; got != "\ufffc" {
		t.Fatalf("reference after restart: %q", got)
	}
	app.captureAfterIdle("restored-reference")
}
