package host

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestBackgroundShellNotificationLinksReadableOutput(t *testing.T) {
	const tail = "FULL-RESULT-END"
	report := strings.Repeat("a", 3000) + tail
	var calls atomic.Int32
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	defer release()
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-gate:
			_, _ = w.Write([]byte(report))
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(service.Close)
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		history := fmt.Sprint(body["messages"])
		switch calls.Add(1) {
		case 1:
			args := fmt.Sprintf(`{"command":"curl -fsS %s","description":"Fetch the full report","run_in_background":true}`, service.URL)
			subagentWireCall(w, model.Chat, "shell", args)
		case 2:
			if !strings.Contains(history, "Running in background: task_") {
				t.Error("shell did not return a background task ID")
			}
			subagentText(w, model.Chat, "Started")
		case 3:
			_, rest, found := strings.Cut(history, "Full output saved. Use read only if needed: ")
			path, _, _ := strings.Cut(rest, "\n")
			if !found || !filepath.IsAbs(path) || filepath.Base(filepath.Dir(path)) != "tool-results" ||
				strings.Contains(history, tail) || strings.Contains(history, "Use task_output for the full result") {
				t.Error("expected a bounded preview with a host-owned output path")
				subagentText(w, model.Chat, "No output")
				return
			}
			if !strings.Contains(history, report[:2048]) || strings.Contains(history, report[:2049]) {
				t.Error("expected a 2048-character output preview")
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != report {
				t.Errorf("saved report differs: got %d bytes, want %d, err=%v", len(data), len(report), err)
			}
			raw, _ := json.Marshal(map[string]string{"path": path})
			subagentWireCall(w, model.Chat, "read", string(raw))
		case 4:
			if !strings.Contains(history, report) {
				t.Error("read could not access the full command output")
			}
			subagentText(w, model.Chat, "Done")
		default:
			t.Error("duplicate background notification")
			subagentText(w, model.Chat, "End")
		}
	}))
	sendGoal(t, core, "Run report")
	initial := waitSubagentState(t, core, runsFinished)
	sid := initial.Runs[0].SessionID
	started, err := core.Snapshot(t.Context(), sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(started.BackgroundTasks) != 1 || started.BackgroundTasks[0].Status != "running" {
		t.Fatalf("expected one running background command, got %d tasks", len(started.BackgroundTasks))
	}
	release()
	state := waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		return len(s.Runs) == 2 && runsFinished(s)
	}, sid)
	if len(state.BackgroundTasks) != 1 || state.BackgroundTasks[0].ID != started.BackgroundTasks[0].ID ||
		state.BackgroundTasks[0].Status != "completed" || state.BackgroundTasks[0].ExitCode != 0 {
		t.Fatal("the original background command did not complete successfully")
	}
	if len(state.Queue) != 0 || calls.Load() != 4 {
		t.Fatalf("unexpected notification delivery: %d calls and %d queued", calls.Load(), len(state.Queue))
	}
}

func TestBackgroundShellReturnsToOriginalConversation(t *testing.T) {
	for _, tc := range []struct {
		name                             string
		protocol                         model.Protocol
		goal, stop, compact, stopCompact bool
	}{
		{name: "success", protocol: model.Chat},
		{name: "while compacting", protocol: model.Chat, compact: true},
		{name: "stop compaction", protocol: model.Chat, compact: true, stopCompact: true},
		{name: "goal", protocol: model.Responses, goal: true},
		{name: "interrupted", protocol: model.Messages, stop: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			waiting := make(chan struct{})
			summarizing, release := make(chan struct{}), make(chan struct{})
			ready := make(chan struct{})
			service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case <-ready:
					w.Write([]byte("task-finished-492"))
				case <-r.Context().Done():
				}
			}))
			defer service.CloseClientConnections()
			t.Cleanup(service.Close)
			cmd := "curl -fsS " + service.URL
			args, err := json.Marshal(map[string]any{"command": cmd, "run_in_background": true, "description": "Wait for response"})
			if err != nil {
				t.Fatal(err)
			}
			core, _ := goalTestCore(t, tc.protocol, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := stringMustRequest(t, r)
				if tc.compact && strings.Contains(body, "Summarize this coding conversation") {
					close(summarizing)
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
					goalResponse(w, tc.protocol, "The existing command is running.", nil, true)
					return
				}
				switch calls.Add(1) {
				case 1:
					goalResponse(w, tc.protocol, "", &model.Call{ID: "exec", Name: "shell", Arguments: string(args)}, true)
				case 2:
					if !strings.Contains(body, "Running in background: task_") {
						t.Error("task ID missing")
					}
					close(waiting)
					if tc.stop {
						select {
						case <-r.Context().Done():
						case <-time.After(12 * time.Second):
							t.Error("not canceled")
						}
						return
					}
					goalResponse(w, tc.protocol, "Started the job.", nil, true)
				case 3:
					if strings.Count(body, "task-finished-492") != 1 || !strings.Contains(body, "Background command task_") {
						t.Error("missing or duplicate completion")
					}
					if tc.goal {
						goalResponse(w, tc.protocol, "", &model.Call{ID: "done", Name: "update_goal", Arguments: `{"status":"complete"}`}, true)
						return
					}
					goalResponse(w, tc.protocol, "Received the result.", nil, true)
				case 4:
					if !tc.goal {
						t.Error("unexpected continuation")
					}
					goalResponse(w, tc.protocol, "Done.", nil, true)
				default:
					http.Error(w, "extra request", http.StatusBadRequest)
				}
			}))
			text := "Run a background check"
			if tc.goal {
				text = "/goal " + text
			}
			sendGoal(t, core, text)
			select {
			case <-waiting:
			case <-time.After(15 * time.Second):
				t.Fatal("task did not start")
			}
			state, _ := core.Snapshot(t.Context())
			sid := state.Sessions[0].ID
			if tc.stop {
				if err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: sid, RunID: contracts.ActiveRunID(state, sid), Text: "keep-user-row-paused", Delivery: contracts.DeliveryFollowUp}); err != nil {
					t.Fatal(err)
				}
				if err := core.StopMessage(t.Context(), contracts.StopMessage{SessionID: sid, RunID: contracts.ActiveRunID(state, sid)}); err != nil {
					t.Fatal(err)
				}
			}
			state = waitSubagentState(t, core, runsFinished, sid)
			if calls.Load() != 2 || len(state.BackgroundTasks) != 1 || state.BackgroundTasks[0].Status != "running" {
				t.Fatalf("calls=%d tasks=%v", calls.Load(), state.BackgroundTasks)
			}
			if tc.goal && !state.Sessions[0].Goal.Running() {
				t.Fatal("goal paused while waiting")
			}
			expected := 2
			if tc.compact {
				expected++
				if err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: sid, Text: "/compact"}); err != nil {
					t.Fatal(err)
				}
				select {
				case <-summarizing:
				case <-time.After(8 * time.Second):
					t.Fatal("compaction did not start")
				}
			}
			close(ready)
			if tc.compact {
				state = waitSubagentState(t, core, func(s contracts.Snapshot) bool {
					core.mu.Lock()
					defer core.mu.Unlock()
					return len(core.state.Queue) == 1 && core.state.Queue[0].Source == "background"
				}, sid)
				if tc.stopCompact {
					if err := core.StopMessage(t.Context(), contracts.StopMessage{SessionID: sid, RunID: contracts.ActiveRunID(state, sid)}); err != nil {
						t.Fatal(err)
					}
					state = waitSubagentState(t, core, runsFinished, sid)
					if calls.Load() != 2 || len(state.Runs) != 2 || state.Runs[1].Status != contracts.RunStatusInterrupted || state.Runs[1].FinishReason != contracts.FinishReasonUserStop {
						t.Fatalf("canceled compaction resumed the conversation: calls=%d runs=%+v", calls.Load(), state.Runs)
					}
					core.mu.Lock()
					defer core.mu.Unlock()
					if len(core.state.Queue) != 1 || core.state.Queue[0].Source != "background" {
						t.Fatal("canceled compaction lost queued task result")
					}
					return
				}
				close(release)
			}
			if tc.stop {
				waitSubagentState(t, core, func(state contracts.Snapshot) bool {
					core.mu.Lock()
					defer core.mu.Unlock()
					return len(core.state.Queue) == 2 && core.state.Queue[1].Source == "background" && !core.hasBackgroundTasksLocked(sid)
				}, sid)
				if calls.Load() != 2 {
					t.Fatal("stopped turn restarted")
				}
				if err := core.RetryMessage(t.Context(), contracts.RetryMessage{SessionID: sid, RunID: contracts.RetryableRunID(state, sid)}); err != nil {
					t.Fatal(err)
				}
			}
			state = waitSubagentState(t, core, func(s contracts.Snapshot) bool { return len(s.Runs) >= 2 && runsFinished(s) }, sid)
			want := int32(3)
			if tc.goal {
				want++
				if state.Sessions[0].Goal.Status != contracts.GoalComplete {
					t.Fatal("incomplete goal")
				}
			}
			if tc.stop {
				if len(state.Queue) != 1 || state.Queue[0].Text != "keep-user-row-paused" || state.Sessions[0].QueuePauseID == "" {
					t.Fatal("continuation consumed the paused user input or retained a background result")
				}
			} else if len(state.Queue) > 0 {
				t.Fatal("unexpected pending input")
			}
			if calls.Load() != want || len(state.Runs) != expected || state.Sessions[0].LastOutcome != "completed" {
				t.Fatalf("calls=%d runs=%+v", calls.Load(), state.Runs)
			}
			for _, msg := range state.Messages[sid] {
				if msg.Role == "user" {
					for _, block := range msg.Blocks {
						if strings.Contains(block.Text, "task-finished-492") {
							t.Error("system result appeared as human message")
						}
					}
				}
			}
		})
	}
}
