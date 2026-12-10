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

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestGoalResumesAfterGatewayTimeoutWithoutClient(t *testing.T) {
	for _, protocol := range []model.Protocol{model.Chat, model.Responses, model.Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			var calls, checks atomic.Int32
			var recovered atomic.Bool
			core, cwd := goalTestCore(t, protocol, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := subagentRequest(t, r)
				if isGoalVerification(body) {
					checks.Add(1)
					goalVerdictResponse(w, protocol, `{"passed":true,"reason":"The written result was checked."}`, true)
					return
				}
				n := calls.Add(1)
				switch {
				case n == 1:
					goalResponse(w, protocol, "", &model.Call{
						ID: "write-once", Name: "Write",
						Arguments: `{"file_path":"result.txt","content":"original"}`,
					}, true)
				case !recovered.Load():
					w.Header().Set("Retry-After", "120")
					http.Error(w, "temporary gateway failure", http.StatusGatewayTimeout)
				default:
					raw, _ := json.Marshal(body)
					if !strings.Contains(string(raw), "write-once") {
						t.Error("the host discarded the written file's receipt")
					}
					goalResponse(w, protocol, "Checked the saved result.", nil, true)
				}
			}))
			sendGoal(t, core, "/goal Write and verify result.txt")
			s, err := core.Snapshot(t.Context())
			if err != nil || len(s.Sessions) != 1 {
				t.Fatalf("missing session: %v", err)
			}
			sessionID := s.Sessions[0].ID
			state := waitSubagentState(t, core, runsFinished, sessionID)
			goal := state.Sessions[0].Goal
			if goal.Status != contracts.GoalActive || goal.Phase != contracts.GoalWaiting || goal.Wait == nil ||
				goal.Wait.Kind != contracts.GoalWaitRetry || goal.Wait.RetryAt == nil ||
				goal.Wait.RetryAt.Sub(goal.UpdatedAt) != 2*time.Minute || !strings.Contains(goal.Reason, "504") {
				t.Fatalf("gateway failure did not schedule a wake-up: %+v", goal)
			}
			priorCalls := calls.Load()
			core.runGoalSchedulerCycle(goal.Wait.RetryAt.Add(-time.Nanosecond))
			if checks.Load() != 0 || calls.Load() != priorCalls {
				t.Fatal("waiting goal called the model before the deadline")
			}
			dir := core.storage.ConfigDirectory()
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}
			store, err := storage.Open(storage.Options{Directory: dir})
			if err != nil {
				t.Fatal(err)
			}
			// Do not initialize client-side views before the scheduler's cold read.
			resumed, err := Open(Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = resumed.Close() })
			recovered.Store(true)
			// No client reads the conversation before this scheduler cycle.
			resumed.runGoalSchedulerCycle(*goal.Wait.RetryAt)
			resumed.runGoalSchedulerCycle(*goal.Wait.RetryAt)
			state = waitSubagentState(t, resumed, runsFinished, sessionID)
			finished := state.Sessions[0].Goal
			if finished.Status != contracts.GoalComplete || finished.ID != goal.ID ||
				len(state.Runs) != 2 || checks.Load() != 1 || calls.Load() != priorCalls+1 {
				t.Fatalf("goal did not resume once: goal=%+v runs=%d work=%d checks=%d", finished, len(state.Runs), calls.Load(), checks.Load())
			}
			body, err := os.ReadFile(filepath.Join(cwd, "result.txt"))
			if err != nil || string(body) != "original" {
				t.Fatalf("saved work changed on resume: %q, %v", body, err)
			}
		})
	}
}

func TestGoalRetryDelay(t *testing.T) {
	now := time.Unix(100, 0)
	for attempt, delay := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 15 * time.Minute} {
		if got := goalRetryTime(now, attempt+1, nil); got.Sub(now) != delay {
			t.Errorf("attempt %d = %s, want %s", attempt+1, got.Sub(now), delay)
		}
	}
}

func TestGoalReconcilesBackgroundTaskWhileWaitingOnAnotherItem(t *testing.T) {
	for _, restart := range []bool{false, true} {
		name := "live task finishes"
		if restart {
			name = "task handle lost on restart"
		}
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := subagentRequest(t, r)
				encoded, _ := json.Marshal(body)
				if !strings.Contains(string(encoded), "Background task build") {
					t.Error("the resumed run did not receive the background outcome")
				}
				if calls.Add(1) == 1 {
					goalResponse(w, model.Chat, "", &model.Call{ID: "settle", Name: "TodoWrite",
						Arguments: `{"todos":[{"id":"phone","text":"Confirm phone","status":"pending","wait":{"kind":"external","reason":"Phone confirmation required."}},{"id":"build","text":"Review build","status":"completed"}]}`}, true)
					return
				}
				goalResponse(w, model.Chat, "Build checked, waiting for the phone.", nil, true)
			}))
			snapshot, _ := core.Snapshot(t.Context())
			if err := core.Execute(t.Context(), contracts.Command{Kind: "session.create", ProjectID: snapshot.Projects[0].ID}); err != nil {
				t.Fatal(err)
			}
			snapshot, _ = core.Snapshot(t.Context())
			sessionID := snapshot.Sessions[0].ID
			scope := func() goalScope {
				core.mu.Lock()
				defer core.mu.Unlock()
				if err := core.ensureSessionDataLocked(sessionID); err != nil {
					t.Fatal(err)
				}
				session := &core.state.Sessions[core.sessionIndex(sessionID)]
				goal := newSessionGoal(contracts.GoalInput{Objective: "Check phone and build."})
				goal.InitialInputID = "input"
				session.Goal = goal
				now := time.Now()
				waitGoal(goal, now, contracts.GoalWaitExternal, nil, "Phone confirmation required.")
				plan := model.Call{ID: "plan", Name: "TodoWrite",
					Arguments: `{"todos":[{"id":"phone","text":"Confirm phone","status":"pending","wait":{"kind":"external","reason":"Phone confirmation required."}},{"id":"build","text":"Review build","status":"pending"}]}`}
				core.history[sessionID] = []model.Message{
					{Role: "assistant", GoalInputID: goal.InitialInputID, Calls: []model.Call{plan}},
					{Role: "tool", CallID: plan.ID, Text: "Saved"},
				}
				core.setGoalCheckpointLocked(sessionID, goalCheckpoint{ID: goal.ID, Tasks: map[string]goalEffect{
					"build": {SessionID: sessionID, RunID: "old", CallID: "bash", Tool: "Bash", TodoID: "build"},
				}})
				if err := core.persistLocked(sessionID); err != nil {
					t.Fatal(err)
				}
				core.evictIdleSessionsLocked()
				if !core.loadedSessions[sessionID] {
					t.Fatal("pending task lost its owning session body")
				}
				return goalScope{sessionID, goal.ID}
			}()
			if restart {
				core = reopenGoalFixture(t, core)
				core.runGoalSchedulerCycle(time.Now())
			} else {
				func() {
					core.mu.Lock()
					defer core.mu.Unlock()
					if core.sessionTools == nil {
						core.sessionTools = make(map[string]*sessionToolSet)
					}
					core.sessionTools[sessionID] = &sessionToolSet{tasks: stubTasks{{ID: "build", Status: "completed"}}, cleanup: func() {}}
					if !core.refreshGoalTasksLocked(scope) {
						t.Fatal("background task result was not saved")
					}
					delete(core.sessionTools, sessionID)
					if err := core.persistLocked(sessionID); err != nil {
						t.Fatal(err)
					}
				}()
				core.runGoalSchedulerCycle(time.Now())
			}
			snapshot = waitSubagentState(t, core, func(s contracts.Snapshot) bool {
				goal := s.Sessions[0].Goal
				if goal == nil || goal.Phase != contracts.GoalWaiting || goal.Wait == nil {
					return false
				}
				if restart {
					return goal.Wait.Kind == contracts.GoalWaitInput
				}
				return calls.Load() == 2 && goal.Wait.Kind == contracts.GoalWaitExternal
			}, sessionID)
			if restart && (calls.Load() != 0 || openGoalQuestion(snapshot.Messages[sessionID]) == nil) {
				t.Fatal("unknown task outcome was not handed to the user before execution")
			}
		})
	}
}

func TestGoalStopCommandsRevokeAPersistedWake(t *testing.T) {
	for _, command := range []string{"goal.pause", "goal.clear"} {
		t.Run(command, func(t *testing.T) {
			var calls atomic.Int32
			core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Retry-After", "120")
				http.Error(w, "temporary gateway failure", http.StatusGatewayTimeout)
			}))
			sendGoal(t, core, "/goal Run unattended")
			snapshot, _ := core.Snapshot(t.Context())
			sessionID := snapshot.Sessions[0].ID
			snapshot = waitSubagentState(t, core, runsFinished, sessionID)
			goal := snapshot.Sessions[0].Goal
			if goal.Wait == nil || goal.Wait.RetryAt == nil {
				t.Fatalf("missing scheduled retry: %+v", goal)
			}
			before := calls.Load()
			if err := core.Execute(t.Context(), contracts.Command{Kind: command, SessionID: sessionID, ID: goal.ID}); err != nil {
				t.Fatal(err)
			}
			reopened := reopenGoalFixture(t, core)
			at := goal.Wait.RetryAt.Add(time.Second)
			reopened.runGoalSchedulerCycle(at)
			reopened.runGoalSchedulerCycle(at)
			snapshot, err := reopened.Snapshot(t.Context(), sessionID)
			if err != nil {
				t.Fatal(err)
			}
			resumed := snapshot.Sessions[0].Goal
			if calls.Load() != before || len(snapshot.Runs) != 1 ||
				command == "goal.pause" && (resumed == nil || resumed.Status != contracts.GoalPaused) ||
				command == "goal.clear" && resumed != nil {
				t.Fatalf("a revoked timer restarted work: calls=%d runs=%d goal=%+v", calls.Load(), len(snapshot.Runs), resumed)
			}
		})
	}
}
