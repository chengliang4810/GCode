//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	binary, artifacts, data, project, ids := projectConversationRows(t)
	first, second := ids["Conversation A"], ids["Conversation B"]
	args := []string{"--local", "--route", "chat/" + first, "--language", "zh-CN", "--width", "1600", "--height", "880"}
	app := startAppReady(t, binary, artifacts, "split", data, "sidebar-session:"+second, append(args, "--appearance", "light")...)
	pointer := func(kind string, x, y float64) {
		t.Helper()
		if err := app.client.call("input", map[string]any{"events": []map[string]any{{"type": kind, "x": x, "y": y}}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	clickTitle := func(key string) {
		t.Helper()
		button := app.waitKey(key).Bounds
		x, y := button.X+button.Width*.75, button.Y+button.Height/2
		pointer("pointerMove", x, y)
		pointer("pointerDown", x, y)
		pointer("pointerUp", x, y)
	}
	clickTitle("conversation-title-button")
	editor := "conversation-rename:" + first
	if got := app.waitKey(editor).Value; got != "Conversation A" {
		t.Fatalf("wrong single title %q", got)
	}
	app.act("input", "focus", "")
	app.waitKey("conversation-title")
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
	drag(first, "pane:"+second+":chat-transcript-list", .5)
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

	// The split is saved with B on the left. A card can cross it without
	// changing either draft, its active editor or the sidebar order.
	savedOrder := func(left, right string) contracts.WorkspaceLayout {
		t.Helper()
		var layout contracts.WorkspaceLayout
		app.await("persisted conversation card order", func() error {
			state, err := readCommittedSnapshot(data)
			if err != nil {
				return err
			}
			layout = state.Settings.WorkspaceLayouts[project]
			root := layout.Root
			if root.First == nil || root.Second == nil || root.First.Session != left || root.Second.Session != right {
				return fmt.Errorf("expected sessions %s, %s in saved layout, got %+v", left, right, root)
			}
			return nil
		})
		return layout
	}
	original := savedOrder(second, first)
	titleA, titleB := "pane-title:"+original.Root.Second.Pane, "pane-title:"+original.Root.First.Pane
	a, b := app.waitKey(titleA).Bounds, app.waitKey(titleB).Bounds
	if a.X <= b.X || a.Y+a.Height > app.waitKey("pane:"+first+":chat-transcript-list").Bounds.Y {
		t.Fatalf("bad split title geometry: A=%v B=%v", a, b)
	}
	x, y := b.X+b.Width/2, b.Y+b.Height/2
	target := a.X + a.Width/2
	pointer("pointerMove", x, y)
	pointer("pointerDown", x, y)
	pointer("pointerMove", x+12, y)
	pointer("pointerMove", target, y+4)
	app.await("the adjacent conversation slides into the vacated space", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		moved, err := tree.findKey(titleA)
		if err != nil {
			return err
		}
		if moved.Bounds.X > b.X+1 {
			return fmt.Errorf("title A has not moved into the left slot: %v", moved.Bounds)
		}
		return nil
	})
	app.capture("cards-moving")
	pointer("pointerUp", target, y+4)
	moved := savedOrder(first, second)
	if moved.Active != original.Active || moved.Root.Ratio != original.Root.Ratio {
		t.Fatalf("drop changed active pane or split ratio: %+v -> %+v", original, moved)
	}
	checkOrder := func() {
		t.Helper()
		left, right := app.waitKey(titleA).Bounds, app.waitKey(titleB).Bounds
		if left.X+left.Width >= right.X || left.Y != right.Y {
			t.Fatalf("split positions after moving B to the right: A=%v B=%v", left, right)
		}
	}
	app.captureAfterIdle("cards-reordered")
	checkOrder()
	for _, id := range []string{first, second} {
		key := "pane:" + id + ":chat-transcript-list"
		list := app.waitKey(key)
		x, y := list.Bounds.X+list.Bounds.Width/2, list.Bounds.Y+list.Bounds.Height/2
		events := []map[string]any{
			{"type": "pointerMove", "x": x, "y": y},
			{"type": "pointerDown", "x": x, "y": y},
			{"type": "pointerUp", "x": x, "y": y},
		}
		if err := app.client.call("input", map[string]any{"events": events}, nil); err != nil {
			t.Fatal(err)
		}
		app.await("clicking the transcript focuses its own composer", func() error {
			tree, err := app.client.tree()
			if err != nil {
				return err
			}
			input, err := tree.findKey("input")
			if err != nil || tree.Focus != input.ID || input.Bounds.X < list.Bounds.X || input.Bounds.X >= list.Bounds.X+list.Bounds.Width {
				return fmt.Errorf("focus=%s input=%s bounds=%v list=%v err=%v", tree.Focus, input.ID, input.Bounds, list.Bounds, err)
			}
			return nil
		})
	}
	app.act("sidebar-new-conversation", "press", "")
	app.waitKey("composer-project-picker")
	app.act("input", "setValue", "新建页草稿")
	drag(first, "pane:chat", .1)
	checkStandalone := func(name string) {
		t.Helper()
		app.waitKey("composer-project-picker")
		app.captureAfterIdle(name)
		tree, err := app.client.tree()
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range tree.Nodes {
			var key string
			if json.Unmarshal(node.Key, &key) != nil {
				continue
			}
			if strings.HasPrefix(key, "pane-title:") || strings.HasPrefix(key, "pane-close:") ||
				strings.HasPrefix(key, "pane-seam:") || (strings.HasPrefix(key, "pane:") && strings.HasSuffix(key, ":input")) {
				t.Fatalf("new conversation exposed %q", key)
			}
		}
	}
	checkStandalone("standalone-new-conversation")
	if got := app.waitKey("input").Value; got != "新建页草稿" {
		t.Fatalf("edge drop changed the new draft: %q", got)
	}
	drag(first, "input", .5)
	app.await("new conversation accepts the reference without splitting", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		input, err := tree.findKey("input")
		if err != nil {
			return err
		}
		if !strings.Contains(input.Value, "新建页草稿") || !strings.Contains(input.Value, "\ufffc") {
			return fmt.Errorf("canvas draft %q", input.Value)
		}
		return nil
	})
	app.captureAfterIdle("standalone-reference")
	app.act("sidebar-session:"+first, "press", "")
	app.waitKey("pane:" + second + ":input")
	if got := app.waitKey("input").Value; got != "保留原稿" {
		t.Fatalf("returning from new conversation changed the draft: %q", got)
	}
	app.stop()
	app = startAppReady(t, binary, artifacts, "restored", data, "pane:"+second+":input", append(args, "--appearance", "dark")...)
	if got := app.waitKey("input").Value; got != "保留原稿" {
		t.Fatalf("original draft: %q", got)
	}
	app.act("pane:"+second+":input", "focus", "")
	app.waitKey("pane:" + first + ":input")
	if got := app.waitKey("input").Value; got != "\ufffc" {
		t.Fatalf("reference after restart: %q", got)
	}
	app.captureAfterIdle("restored-reference")
	checkOrder()
	clickTitle(titleA)
	app.waitKey(editor)
	app.act(editor, "setValue", "已更新的会话标题")
	app.captureAfterIdle("split-rename")
	app.act("input", "focus", "")
	app.await("renamed conversation persisted without moving the cards", func() error {
		snapshot, err := readCommittedSnapshot(data)
		if err != nil {
			return err
		}
		for _, session := range snapshot.Sessions {
			if session.ID == first && session.Title == "已更新的会话标题" {
				return nil
			}
		}
		return fmt.Errorf("updated title missing from saved sessions")
	})
	checkOrder()
	if got := app.waitKey("input").Value; got != "保留原稿" {
		t.Fatalf("rename changed draft %q", got)
	}
	app.act("sidebar-new-conversation", "press", "")
	checkStandalone("standalone-dark")
	if got := app.waitKey("input").Value; !strings.Contains(got, "新建页草稿") || !strings.Contains(got, "\ufffc") {
		t.Fatalf("canvas draft lost after restart: %q", got)
	}
}
