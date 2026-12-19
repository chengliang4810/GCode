//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestDesktopLocalGoalTodoStack(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			var calls atomic.Int32
			var ordinaryRunning, ordinaryRequested atomic.Bool
			finishOrdinary := make(chan struct{})
			waiting := make(chan struct{})
			shutdown := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if ordinaryRequested.Load() {
					ordinaryRunning.Store(true)
					select {
					case <-finishOrdinary:
						fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ORDINARY_TASK_ANSWERED\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
					case <-r.Context().Done():
					case <-shutdown:
					}
					return
				}
				n := calls.Add(1)
				if n == 2 {
					close(waiting)
					select {
					case <-r.Context().Done():
						return
					case <-shutdown:
						return
					}
				}
				if n > 6 {
					http.Error(w, "unexpected goal continuation", http.StatusBadRequest)
					return
				}
				if n == 4 {
					fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"goal-done","function":{"name":"update_goal","arguments":"{\"status\":\"complete\"}"}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n")
					return
				}
				if n == 1 || n == 3 {
					var items []map[string]string
					for i := range 8 {
						status := "completed"
						if n == 1 {
							status = "pending"
							if i < 2 {
								status = "completed"
							} else if i == 2 {
								status = "in_progress"
							}
						}
						items = append(items, map[string]string{"step": fmt.Sprintf("Goal task %d", i+1), "status": status})
					}
					if n == 3 && !strings.Contains(string(body), "Edited native goal") {
						t.Error("resume lost the saved objective")
					}
					args, _ := json.Marshal(map[string]any{"plan": items})
					fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"goal-todo-%d\",\"function\":{\"name\":\"update_plan\",\"arguments\":%s}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", n, strconv.Quote(string(args)))
					return
				}
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"GOAL_WORK_READY\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			}))
			defer server.Close()
			defer close(shutdown)
			data := filepath.Join(artifacts, "data")
			sessionID := createGoalConversation(t, data, server.URL)
			width, height := "1320", "880"
			if appearance == "dark" {
				width, height = "900", "600"
			}
			app := startApp(t, binary, artifacts, "stack", data, "--local", "--appearance", appearance, "--width", width, "--height", height)
			app.act("back-to-conversations", "press", "")
			app.act("sidebar-session:"+sessionID, "press", "")
			if err := app.client.call("idle", map[string]int{"timeout": 2000}, nil); err != nil {
				t.Fatal(err)
			}
			app.act("goal-create:"+sessionID, "press", "")
			app.act("goal-editor-input:"+sessionID, "setValue", "Original native goal")
			app.act("goal-editor-budget:"+sessionID, "setValue", "4500")
			app.capture("create-goal")
			app.act("goal-editor-save:"+sessionID, "press", "")
			app.await("first tool action completed", func() error {
				select {
				case <-waiting:
					return nil
				default:
					return fmt.Errorf("waiting for update_plan")
				}
			})
			key := "todo-panel:main:" + sessionID
			app.waitKey(key + ":toggle")
			app.waitKey("composer-goal:" + sessionID)
			app.await("todo and goal attach above the composer", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				todo, err := tree.findKey(key)
				if err != nil {
					return err
				}
				goal, err := tree.findKey("composer-goal:" + sessionID)
				if err != nil {
					return err
				}
				input, err := tree.findKey("input")
				if err != nil {
					return err
				}
				if todo.Bounds.Y+todo.Bounds.Height > goal.Bounds.Y+.5 || goal.Bounds.Y+goal.Bounds.Height > input.Bounds.Y ||
					todo.Bounds.X-goal.Bounds.X != 12 || goal.Bounds.X+goal.Bounds.Width-todo.Bounds.X-todo.Bounds.Width != 12 {
					return fmt.Errorf("incorrect composer stack: todo=%+v goal=%+v input=%+v", todo.Bounds, goal.Bounds, input.Bounds)
				}
				return nil
			})
			app.capture("collapsed-stack")
			groupKey := app.awaitKeyPrefix("activity-toggle:")
			app.act(groupKey, "press", "")
			itemKey := app.awaitKeyPrefix("activity-item-toggle:")
			app.act(itemKey, "press", "")
			app.await("todo tool detail exposes every status", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				for _, text := range []string{"[x] Goal task 1", "[~] Goal task 3", "[ ] Goal task 4"} {
					if !activityTreeContains(tree, text) {
						return fmt.Errorf("missing formatted todo detail %q", text)
					}
				}
				return nil
			})
			app.capture("todo-tool-detail")
			app.act(groupKey, "press", "")
			app.act(key+":toggle", "press", "")
			app.waitKey(key + ":text:2")
			app.await("expanded rows are inside the tray", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				panel, err := tree.findKey(key)
				if err != nil {
					return err
				}
				row, err := tree.findKey(key + ":text:3")
				if err != nil {
					return err
				}
				if row.Bounds.Y+row.Bounds.Height > panel.Bounds.Y+panel.Bounds.Height {
					return fmt.Errorf("todo rows are still clipped")
				}
				return nil
			})
			app.capture("expanded-stack")
			app.act("input", "setValue", "Keep the message draft")
			app.act("goal-edit:"+sessionID, "press", "")
			app.act("goal-editor-input:"+sessionID, "setValue", "Keep the unsaved goal draft")
			app.act("dialog-close", "press", "")
			app.await("goal editor has closed before reopening", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if _, err := tree.findKey("goal-editor-input:" + sessionID); err == nil {
					return fmt.Errorf("goal editor is still closing")
				}
				return nil
			})
			app.act("goal-edit:"+sessionID, "press", "")
			editorValue := func(expected string) {
				t.Helper()
				app.await("goal editor value is "+expected, func() error {
					tree, err := app.client.tree()
					if err != nil {
						return err
					}
					node, err := tree.findKey("goal-editor-input:" + sessionID)
					if err != nil {
						return err
					}
					if node.Value != expected {
						return fmt.Errorf("goal draft=%q, want %q", node.Value, expected)
					}
					return nil
				})
			}
			editorValue("Keep the unsaved goal draft")
			app.act("goal-editor-reload:"+sessionID, "press", "")
			editorValue("Original native goal")
			app.act("goal-editor-input:"+sessionID, "setValue", "Edited native goal")
			app.act("goal-editor-budget:"+sessionID, "setValue", "5000")
			app.capture("goal-editor")
			app.act("goal-editor-save:"+sessionID, "press", "")
			app.await("real core saves the goal edit", func() error {
				state, err := readCommittedSnapshot(data)
				if err != nil {
					return err
				}
				for _, session := range state.Sessions {
					if session.ID == sessionID && session.Goal != nil && session.Goal.Objective == "Edited native goal" && session.Goal.Revision > 1 && session.Goal.TokenBudget != nil && *session.Goal.TokenBudget == 5000 {
						return nil
					}
				}
				return fmt.Errorf("edited objective has not been persisted")
			})

			app.act("goal-toggle:"+sessionID, "press", "")
			app.await("goal pauses its owned run", func() error {
				state, err := readCommittedSnapshot(data)
				if err != nil {
					return err
				}
				for _, session := range state.Sessions {
					if session.ID == sessionID && session.Goal != nil && session.Goal.Status == contracts.GoalPaused && session.Status == contracts.Idle {
						return nil
					}
				}
				return fmt.Errorf("goal has not paused")
			})
			app.waitKey(key + ":dismiss")
			app.capture("paused-stack")
			paused, err := readCommittedSnapshot(data)
			if err != nil {
				t.Fatal(err)
			}
			var pausedGoalID string
			for _, session := range paused.Sessions {
				if session.ID == sessionID {
					pausedGoalID = session.Goal.ID
				}
			}
			ordinaryRequested.Store(true)
			app.act("input", "setValue", "Answer an independent question")
			app.act("send", "press", "")
			app.await("ordinary task is running with the goal paused", func() error {
				if !ordinaryRunning.Load() {
					return fmt.Errorf("ordinary worker has not started")
				}
				return nil
			})
			app.act("input", "setValue", "Keep the message draft")
			app.await("goal remains paused during the independent task", func() error {
				state, err := readCommittedSnapshot(data)
				if err != nil {
					return err
				}
				for _, session := range state.Sessions {
					if session.ID == sessionID && session.Status == contracts.Working && session.Goal != nil && session.Goal.ID == pausedGoalID && session.Goal.Status == contracts.GoalPaused {
						return nil
					}
				}
				return fmt.Errorf("paused goal not found")
			})
			close(finishOrdinary)
			app.await("independent task finishes without resuming goal", func() error {
				state, err := readCommittedSnapshot(data)
				if err != nil {
					return err
				}
				for _, session := range state.Sessions {
					if session.ID == sessionID && session.Status == contracts.Idle && session.Goal != nil && session.Goal.Status == contracts.GoalPaused && session.Goal.ID == pausedGoalID && calls.Load() == 2 {
						return nil
					}
				}
				return fmt.Errorf("waiting for idle conversation")
			})
			ordinaryRequested.Store(false)
			app.act("goal-toggle:"+sessionID, "press", "")
			app.await("goal completes after resume", func() error {
				state, err := readCommittedSnapshot(data)
				if err != nil {
					return err
				}
				for _, session := range state.Sessions {
					if session.ID == sessionID && session.Goal != nil && session.Goal.Status == contracts.GoalComplete && session.Status == contracts.Idle {
						if session.Goal.ID != pausedGoalID || session.Goal.Revision < 3 || session.Goal.TokenBudget == nil || *session.Goal.TokenBudget != 5000 {
							return fmt.Errorf("resume did not isolate execution while retaining the saved revision")
						}
						return nil
					}
				}
				return fmt.Errorf("goal has not completed")
			})
			app.await("finished todo tray hides while goal remains", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if _, err := tree.findKey(key + ":toggle"); err == nil {
					return fmt.Errorf("completed todos still visible")
				}
				input, err := tree.findKey("input")
				if err != nil || input.Value != "Keep the message draft" {
					return fmt.Errorf("goal controls lost composer draft: %q (%v)", input.Value, err)
				}
				return nil
			})
			app.capture("complete-goal")
			app.act("goal-clear:"+sessionID, "press", "")
			app.await("clear removes goal header", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if _, err := tree.findKey("composer-goal:" + sessionID); err == nil {
					return fmt.Errorf("cleared goal remains visible")
				}
				return nil
			})
		})
	}
}

func TestDesktopLocalGoalBudget(t *testing.T) {
	binary, artifacts := testPaths(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		if calls.Add(1) > 7 {
			http.Error(w, "unexpected continuation", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		switch {
		case strings.Contains(string(request), "confirmed-budget"):
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Checked the build."},"finish_reason":"stop"}]}`)
		case strings.Contains(string(request), "Verify the final build"):
			fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"confirmed-budget","function":{"name":"update_goal","arguments":"{\"status\":\"complete\"}"}}]},"finish_reason":"tool_calls"}]}`)
		default:
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"First review complete."},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":4,"total_tokens":24}}`)
		}
		fmt.Fprint(w, "\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	data := filepath.Join(artifacts, "data")
	sessionID := createGoalConversation(t, data, server.URL)
	app := startAppReady(t, binary, artifacts, "budget", data, "back-to-conversations", "--local", "--language", "zh-CN", "--appearance", "light", "--width", "900", "--height", "600")
	app.act("back-to-conversations", "press", "")
	app.act("sidebar-session:"+sessionID, "press", "")
	wait := func(status contracts.GoalStatus) *contracts.SessionGoal {
		t.Helper()
		var goal *contracts.SessionGoal
		app.await("saved goal status "+string(status), func() error {
			state, err := readCommittedSnapshot(data)
			if err != nil {
				return err
			}
			for _, session := range state.Sessions {
				if session.ID == sessionID && session.Status == contracts.Idle && session.Goal != nil && session.Goal.Status == status {
					goal = session.Goal
					return nil
				}
			}
			return fmt.Errorf("goal has not settled")
		})
		return goal
	}
	app.act("goal-create:"+sessionID, "press", "")
	app.act("goal-editor-input:"+sessionID, "setValue", "Review the build")
	app.act("goal-editor-budget:"+sessionID, "setValue", "10")
	app.act("goal-editor-save:"+sessionID, "press", "")
	limited := wait(contracts.GoalBudgetLimited)
	if limited.TokensUsed < 24 || limited.TokenBudget == nil || *limited.TokenBudget != 10 {
		t.Fatalf("usage not recorded: %+v", limited)
	}
	app.waitKey("goal-usage:" + sessionID)
	app.capture("limited")
	requests := calls.Load()
	app.act("goal-edit:"+sessionID, "press", "")
	app.act("goal-editor-input:"+sessionID, "setValue", "Verify the final build")
	app.act("goal-editor-budget:"+sessionID, "setValue", "")
	app.capture("increase-budget")
	app.act("goal-editor-save:"+sessionID, "press", "")
	complete := wait(contracts.GoalComplete)
	if complete.ID != limited.ID || complete.Objective != "Verify the final build" || complete.TokenBudget != nil || calls.Load() <= requests {
		t.Fatalf("unexpected completed goal: %+v", complete)
	}
	app.capture("complete")
}

func createGoalConversation(t *testing.T, data, baseURL string) string {
	t.Helper()
	store, err := storage.Open(storage.Options{Directory: data})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionCore(t, engine.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	settings := snapshot.Settings
	settings.Appearance.ReduceMotion = true
	if err := core.Execute(t.Context(), contracts.Command{Kind: "settings.update", Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	provider := model.Provider{ID: "goal", Name: "Local", Protocol: model.Chat, BaseURL: baseURL, Models: []model.Model{{ID: "test"}}}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: provider}}); err != nil {
		t.Fatal(err)
	}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "session.create", Name: "Goal and todos"}); err != nil {
		t.Fatal(err)
	}
	snapshot, err = core.Snapshot(t.Context())
	if err != nil || len(snapshot.Sessions) != 1 {
		t.Fatalf("sessions: %v %v", snapshot.Sessions, err)
	}
	sessionID := snapshot.Sessions[0].ID
	modelID := "goal/test"
	if err := core.Execute(t.Context(), contracts.Command{Kind: "session.update", SessionID: sessionID,
		Session: &contracts.SessionUpdate{ID: sessionID, ModelID: &modelID}}); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	return sessionID
}
