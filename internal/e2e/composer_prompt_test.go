//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func installProjectPrompts(t *testing.T, root string) {
	t.Helper()
	for file, body := range map[string]string{
		"prompts/review.md":    "REVIEW $ARGUMENTS\n",
		"skills/docs/SKILL.md": "---\nname: docs\ndescription: Inspect the project documentation\n---\nSKILL INSTRUCTIONS E2E\n",
	} {
		target := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDesktopLocalPromptReferences(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			requests := make(chan string, 8)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(io.LimitReader(r.Body, 2<<20))
				select {
				case requests <- string(body):
				default:
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Reference received.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			}))
			defer server.Close()
			data, workspace := filepath.Join(artifacts, "data"), filepath.Join(artifacts, "workspace")
			if err := os.MkdirAll(workspace, 0700); err != nil {
				t.Fatal(err)
			}
			store, err := storage.Open(storage.Options{Directory: data})
			if err != nil {
				t.Fatal(err)
			}
			installProjectPrompts(t, data)
			core, err := openExecutionCore(t, engine.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			provider := model.Provider{ID: "prompt", Name: "Project prompts", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "test"}}}
			for _, command := range []contracts.Command{
				{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: provider}},
				{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: workspace, Name: "Project prompts"}},
			} {
				if err := core.Execute(context.Background(), command); err != nil {
					_ = core.Close()
					t.Fatal(err)
				}
			}
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}
			app := startApp(t, binary, artifacts, "references", data, "--local", "--appearance", appearance, "--width", "900")
			app.act("back-to-conversations", "press", "")
			app.await("composer has no standalone goal shortcut", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				for _, node := range tree.Nodes {
					if node.Label == "Goal" || node.Label == "Start a goal" {
						return fmt.Errorf("unexpected composer shortcut: %q", node.Label)
					}
				}
				return nil
			})
			app.capture("composer")
			app.act("input", "setValue", "/rev")
			app.act("input", "focus", "")
			app.waitKey("prompt-choice:command:review")
			app.assertPromptAbove()
			app.capture("slash-picker")
			app.act("prompt-choice:command:review", "press", "")
			app.await("mouse selection inserts the command atom", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				node, err := tree.findKey("input")
				if err != nil {
					return err
				}
				if node.Value != "\ufffc " {
					return fmt.Errorf("command reference not inserted: %q", node.Value)
				}
				return nil
			})
			app.act("input", "focus", "")
			// insertText is an explicit automation protocol action. Text events
			// require OS window focus, which the runner does not take from the user.
			if err := app.client.call("act", map[string]any{"key": "input", "action": "insertText", "text": "请检查 /doc"}, nil); err != nil {
				t.Fatal(err)
			}
			app.waitKey("prompt-choice:skill:docs")
			app.assertPromptAbove()
			app.capture("skill-picker")
			app.act("prompt-choice:skill:docs", "press", "")
			app.await("resource selection inserts the skill atom", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				node, err := tree.findKey("input")
				if err != nil {
					return err
				}
				if strings.Count(node.Value, "\ufffc") != 2 {
					return fmt.Errorf("skill reference not inserted: %q", node.Value)
				}
				return nil
			})
			app.capture("selected-tokens")
			app.act("send", "press", "")
			var bodies []string
			app.await("provider receives expanded command and selected skill", func() error {
				for drained := false; !drained; {
					select {
					case body := <-requests:
						bodies = append(bodies, body)
					default:
						drained = true
					}
				}
				if len(bodies) == 0 {
					return fmt.Errorf("provider has not received the message")
				}
				for _, body := range bodies {
					if strings.Contains(body, "REVIEW") && strings.Contains(body, "SKILL.md") && !strings.Contains(body, "SKILL INSTRUCTIONS E2E") && !strings.Contains(body, "gcode://") {
						return nil
					}
				}
				return fmt.Errorf("provider request does not carry the expanded command and the selected skill: %s", bodies[len(bodies)-1])
			})
			var acceptedID string
			app.await("canonical reference persisted in completed conversation", func() error {
				snapshot, err := readCommittedSnapshot(data)
				if err != nil {
					return err
				}
				for _, session := range snapshot.Sessions {
					if session.Status != contracts.Idle || session.LastOutcome != "completed" || strings.Contains(session.Title, "gcode://") {
						continue
					}
					for _, message := range snapshot.Messages[session.ID] {
						if message.Role == "user" && len(message.Blocks) > 0 && strings.Contains(message.Blocks[0].Text, "gcode://command/review") && strings.Contains(message.Blocks[0].Text, "gcode://skill/docs") {
							acceptedID = session.ID
							return nil
						}
					}
				}
				return fmt.Errorf("completed conversation with canonical references is missing")
			})
			app.capture("rendered-message")
			app.stop()
			restarted := startApp(t, binary, artifacts, "restart", data, "--local", "--appearance", appearance, "--width", "900")
			restarted.act("back-to-conversations", "press", "")
			restarted.act("sidebar-session:"+acceptedID, "press", "")
			restarted.await("reference labels restored from persisted canonical input", func() error {
				tree, err := restarted.client.tree()
				if err != nil {
					return err
				}
				for _, node := range tree.Nodes {
					if strings.Contains(node.Label, "请检查") && strings.Contains(node.Label, "docs") {
						return nil
					}
				}
				return fmt.Errorf("restored reference message is not visible")
			})
			restarted.capture("restored-message")
			// Reproduce the user's mixed inline command example without sending it.
			restarted.act("input", "setValue", "你好 /in")
			restarted.act("input", "focus", "")
			restarted.act("prompt-choice:command:init", "press", "")
			restarted.await("inline Init inserted", func() error {
				tree, err := restarted.client.tree()
				if err != nil {
					return err
				}
				node, err := tree.findKey("input")
				if err != nil {
					return err
				}
				if node.Value != "你好 \ufffc " {
					return fmt.Errorf("inline Init missing: %q", node.Value)
				}
				return nil
			})
			restarted.act("input", "focus", "")
			if err := restarted.client.call("act", map[string]any{"key": "input", "action": "insertText", "text": "/go"}, nil); err != nil {
				t.Fatal(err)
			}
			restarted.act("prompt-choice:command:goal", "press", "")
			restarted.await("mixed inline commands inserted", func() error {
				tree, err := restarted.client.tree()
				if err != nil {
					return err
				}
				node, err := tree.findKey("input")
				if err != nil {
					return err
				}
				if node.Value != "你好 \ufffc \ufffc " {
					return fmt.Errorf("mixed command references missing: %q", node.Value)
				}
				return nil
			})
			restarted.capture("init-goal-inline")
		})
	}
}

func (app *nativeApp) assertPromptAbove() {
	app.t.Helper()
	app.await("prompt picker remains above the composer", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		panel, err := tree.findKey("prompt-picker")
		if err != nil {
			return err
		}
		input, err := tree.findKey("input")
		if err != nil {
			return err
		}
		if panel.Bounds.Height <= 0 || panel.Bounds.Y < 0 || panel.Bounds.Y+panel.Bounds.Height > input.Bounds.Y {
			return fmt.Errorf("picker is not above input: picker=%+v input=%+v", panel.Bounds, input.Bounds)
		}
		return nil
	})
}

func TestDesktopPromptPickerOverGoalTodos(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data, workspace := filepath.Join(artifacts, "data"), filepath.Join(artifacts, "workspace")
			if err := os.MkdirAll(workspace, 0700); err != nil {
				t.Fatal(err)
			}
			store, err := storage.Open(storage.Options{Directory: data})
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(data, "prompts")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			for i := range 20 {
				path := filepath.Join(dir, fmt.Sprintf("command-%02d.md", i))
				if err := os.WriteFile(path, []byte("Inspect $ARGUMENTS\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var sent atomic.Bool
			progressed := make(chan struct{}, 1)
			release := make(chan struct{})
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "text/event-stream")
				if !sent.Swap(true) {
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"overlay-plan\",\"function\":{\"name\":\"update_plan\",\"arguments\":\"{\\\"plan\\\":[{\\\"step\\\":\\\"Inspect controls\\\",\\\"status\\\":\\\"in_progress\\\"},{\\\"step\\\":\\\"Inspect overlap\\\",\\\"status\\\":\\\"pending\\\"}]}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
					return
				}
				select {
				case progressed <- struct{}{}:
				default:
				}
				select {
				case <-release:
				case <-r.Context().Done():
				}
			}))
			t.Cleanup(func() { close(release); provider.Close() })
			core, err := openExecutionCore(t, engine.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = core.Close() })
			configureChat(t, core, provider.URL)
			execute(t, core, contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: workspace, Name: "Overlay"}})
			project := snapshot(t, core).Projects[0]
			execute(t, core, contracts.Command{Kind: "session.create", ProjectID: project.ID, Name: "Goal and progress"})
			session := snapshot(t, core).Sessions[0]
			execute(t, core, contracts.Command{Kind: "goal.set", SessionID: session.ID, Goal: &contracts.GoalInput{Objective: "Keep the command picker above the composer.\nCover the existing goal details.\nCover the existing task list."}})
			select {
			case <-progressed:
			case <-time.After(stateTimeout):
				t.Fatal("progress update did not reach the model")
			}
			goal := snapshot(t, core, session.ID).Sessions[0].Goal
			if goal == nil {
				t.Fatal("no active goal")
			}
			execute(t, core, contracts.Command{Kind: "goal.pause", SessionID: session.ID, ID: goal.ID})
			closeProfile(t, core)
			app := startApp(t, binary, artifacts, "overlay", data, "--local", "--appearance", appearance, "--width", "900", "--height", "600")
			app.act("back-to-conversations", "press", "")
			app.act("sidebar-session:"+session.ID, "press", "")
			if err := app.client.call("idle", map[string]int{"timeout": 2000}, nil); err != nil {
				t.Fatal(err)
			}
			app.await("attached panels stay inside composer controls", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				attach, err := tree.findKey("attach")
				if err != nil {
					return err
				}
				send, err := tree.findKey("send")
				if err != nil {
					return err
				}
				for _, key := range []string{"composer-goal:" + session.ID, "todo-panel:main:" + session.ID} {
					panel, err := tree.findKey(key)
					if err != nil {
						return err
					}
					if panel.Bounds.X < attach.Bounds.X-2 || panel.Bounds.X+panel.Bounds.Width > send.Bounds.X+send.Bounds.Width+2 {
						return fmt.Errorf("attached panel exceeds composer controls: panel=%+v attach=%+v send=%+v", panel.Bounds, attach.Bounds, send.Bounds)
					}
				}
				return nil
			})
			app.capture("goal-and-todos")
			app.act("input", "focus", "")
			app.act("input", "setValue", "/")
			app.waitKey("prompt-choice:command:init")
			app.assertPromptAbove()
			app.await("popup overlaps goal details and todos", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				panel, err := tree.findKey("prompt-picker")
				if err != nil {
					return err
				}
				overlaps := func(node accessNode) bool {
					a, b := panel.Bounds, node.Bounds
					return a.X < b.X+b.Width && b.X < a.X+a.Width && a.Y < b.Y+b.Height && b.Y < a.Y+a.Height
				}
				goalNode, goalErr := tree.findKey("composer-goal:" + session.ID)
				todoNode, todoErr := tree.findKey("todo-panel:main:" + session.ID)
				goal, todo := goalErr == nil && overlaps(goalNode), todoErr == nil && overlaps(todoNode)
				if !goal || !todo {
					return fmt.Errorf("popup does not overlap both regions: goal=%t todo=%t, panel=%+v", goal, todo, panel.Bounds)
				}
				return nil
			})
			app.capture("picker-over-goal-and-todos")
			app.act("prompt-choice:command:init", "press", "")
			app.await("occluding menu remains selectable", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				node, err := tree.findKey("input")
				if err != nil {
					return err
				}
				if node.Value != "\ufffc " {
					return fmt.Errorf("candidate did not reach composer: %q", node.Value)
				}
				return nil
			})
		})
	}
}
