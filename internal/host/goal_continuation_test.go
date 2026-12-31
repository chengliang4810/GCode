package host

import (
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestGoalAutoContinuationStopsAfterEmptyReplies(t *testing.T) {
	for _, protocol := range []model.Protocol{model.Chat, model.Responses, model.Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			var calls atomic.Int32
			core, _ := goalTestCore(t, protocol, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				if n > 7 {
					http.Error(w, "unexpected continuation", 400)
					return
				}
				text := "  "
				if n == 4 {
					text = "A relevant observation."
				}
				goalResponse(w, protocol, text, nil, true)
			}))
			sendGoal(t, core, "/goal Check the local project")
			state, _ := core.Snapshot(t.Context())
			id := state.Sessions[0].ID
			state = waitSubagentState(t, core, runsFinished, id)
			goal := state.Sessions[0].Goal
			if calls.Load() != 7 || goal.Status != contracts.GoalBlocked || goal.ActiveSince != nil || goal.TokensUsed != 56 {
				t.Fatalf("after %d requests: %+v", calls.Load(), goal)
			}
		})
	}
}

func TestGoalShellStartupFailureDiffersFromCommandExit(t *testing.T) {
	for _, unavailable := range []bool{false, true} {
		t.Run(fmt.Sprintf("missing_%t", unavailable), func(t *testing.T) {
			var calls atomic.Int32
			core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				switch n {
				case 1, 3, 5:
					goalResponse(w, model.Chat, "", &model.Call{
						ID: fmt.Sprintf("cmd-%d", n), Name: "shell",
						Arguments: `{"command":"exit 7","description":"Check exit code 7"}`,
					}, true)
				case 2, 4, 6:
					goalResponse(w, model.Chat, "Reported the result.", nil, true)
				case 7:
					goalResponse(w, model.Chat, "", &model.Call{ID: "done", Name: "update_goal", Arguments: `{"status":"complete"}`}, true)
				case 8:
					goalResponse(w, model.Chat, "Done.", nil, true)
				default:
					http.Error(w, "unexpected continuation", 400)
				}
			}))
			if unavailable {
				empty := t.TempDir()
				t.Setenv("PATH", empty)
				if runtime.GOOS == "windows" {
					t.Setenv("GCODE_GIT_BASH_PATH", "")
					for _, key := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA", "SystemRoot"} {
						t.Setenv(key, empty)
					}
				}
			}
			sendGoal(t, core, "/goal Collect three exit codes")
			state, _ := core.Snapshot(t.Context())
			id := state.Sessions[0].ID
			state = waitSubagentState(t, core, runsFinished, id)
			goal := state.Sessions[0].Goal
			expected, count := contracts.GoalComplete, int32(8)
			wantError := "exit status 7"
			if unavailable {
				expected, count = contracts.GoalBlocked, 6
				wantError = agent.ErrShellUnavailable.Error() + ": " + core.shellRuntime().Name
			}
			attempts := 0
			for _, message := range state.Messages[id] {
				for _, block := range message.Blocks {
					tool := block.Tool
					if tool == nil || tool.Name != "shell" {
						continue
					}
					attempts++
					if !tool.IsError || tool.Status != "failed" || tool.Output != wantError {
						t.Errorf("shell attempt %d: status=%s output=%q, want %q", attempts, tool.Status, tool.Output, wantError)
					}
				}
			}
			if attempts != 3 {
				t.Errorf("got %d shell attempts, want 3", attempts)
			}
			if calls.Load() != count || goal.Status != expected {
				t.Fatalf("after %d requests: %+v", calls.Load(), goal)
			}
		})
	}
}

func TestRunningGoalEditSupersedesInFlightCompletion(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		switch n := calls.Add(1); n {
		case 1:
			close(entered)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			goalResponse(w, model.Chat, "", &model.Call{ID: "old", Name: "update_goal", Arguments: `{"status":"complete"}`}, true)
		case 2:
			if !strings.Contains(req.Messages[0].Content, "new objective") || !strings.Contains(req.Messages[0].Content, "updated") || !strings.Contains(req.Messages[len(req.Messages)-1].Content, "goal changed") {
				t.Error("the revised goal and stale-update conflict were not delivered together")
			}
			goalResponse(w, model.Chat, "", &model.Call{ID: "new", Name: "update_goal", Arguments: `{"status":"complete"}`}, true)
		case 3:
			goalResponse(w, model.Chat, "Checked the new objective.", nil, true)
		default:
			http.Error(w, "unexpected continuation", 400)
		}
	}))
	sendGoal(t, core, "/goal old objective")
	select {
	case <-entered:
	case <-time.After(8 * time.Second):
		t.Fatal("no goal request")
	}
	state, err := core.Snapshot(t.Context())
	if err != nil {
		close(release)
		t.Fatal(err)
	}
	state, err = core.Snapshot(t.Context(), state.Sessions[0].ID)
	if err != nil || state.Sessions[0].Goal == nil {
		close(release)
		t.Fatal("missing goal", err)
	}
	session := state.Sessions[0]
	err = core.UpdateGoal(t.Context(), contracts.UpdateGoal{Action: contracts.GoalEdit, SessionID: session.ID, ID: session.Goal.ID, GoalEdit: &contracts.GoalEditInput{ExpectedRevision: session.Goal.Revision, Objective: "new objective"}})
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	state = waitSubagentState(t, core, runsFinished, session.ID)
	goal := state.Sessions[0].Goal
	if calls.Load() != 3 || goal.Status != contracts.GoalComplete || goal.Objective != "new objective" {
		t.Fatal(calls.Load(), goal)
	}
}
