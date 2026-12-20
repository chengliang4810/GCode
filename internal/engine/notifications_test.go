package engine

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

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
			cmd := "until [ -f ready ]; do sleep 0.05; done; cat ready"
			if agent.DefaultShell() == "powershell" {
				cmd = "while (!(Test-Path -LiteralPath ready)) { Start-Sleep -Milliseconds 50 }; Get-Content -Raw ready"
			}
			args, err := json.Marshal(map[string]any{"command": cmd, "run_in_background": true, "description": "Wait for file"})
			if err != nil {
				t.Fatal(err)
			}
			core, workspace := goalTestCore(t, tc.protocol, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
				if err := core.StopMessage(t.Context(), contracts.StopMessage{SessionID: sid}); err != nil {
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
			if err := os.WriteFile(filepath.Join(workspace, "ready"), []byte("task-finished-492"), 0600); err != nil {
				t.Fatal(err)
			}
			if tc.compact {
				waitSubagentState(t, core, func(s contracts.Snapshot) bool {
					core.mu.Lock()
					defer core.mu.Unlock()
					return len(core.state.Queue) == 1 && core.state.Queue[0].Source == "background"
				}, sid)
				if tc.stopCompact {
					if err := core.StopMessage(t.Context(), contracts.StopMessage{SessionID: sid}); err != nil {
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
					return len(core.state.Queue) > 0 && !core.hasBackgroundTasksLocked(sid)
				}, sid)
				if calls.Load() != 2 {
					t.Fatal("stopped turn restarted")
				}
				if err := core.RetryMessage(t.Context(), contracts.RetryMessage{SessionID: sid}); err != nil {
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
			if calls.Load() != want || len(state.Runs) != expected || len(state.Queue) > 0 || state.Sessions[0].LastOutcome != "completed" {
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
