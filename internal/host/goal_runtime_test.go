package host

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestGoalToolLifecycleAcrossProtocols(t *testing.T) {
	for _, protocol := range []model.Protocol{model.Chat, model.Responses, model.Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			var calls atomic.Int32
			core, _ := goalTestCore(t, protocol, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				for _, name := range []string{"get_goal", "create_goal", "update_goal"} {
					if !strings.Contains(string(body), name) {
						t.Errorf("missing %s", name)
					}
				}
				switch calls.Add(1) {
				case 1:
					goalResponse(w, protocol, "", &model.Call{ID: "create", Name: "create_goal", Arguments: `{"objective":"Inspect local sources","token_budget":1000}`}, true)
				case 2:
					if !strings.Contains(string(body), "remainingTokens") {
						t.Error("missing structured goal result")
					}
					goalResponse(w, protocol, "Work in progress", nil, true)
				case 3:
					if !strings.Contains(string(body), "Continue the active goal") {
						t.Error("missing continuation")
					}
					goalResponse(w, protocol, "", &model.Call{ID: "read", Name: "get_goal", Arguments: "{}"}, true)
				case 4:
					goalResponse(w, protocol, "", &model.Call{ID: "finish", Name: "update_goal", Arguments: `{"status":"complete"}`}, true)
				case 5:
					if !strings.Contains(string(body), "completionBudgetReport") {
						t.Error("missing completion report")
					}
					goalResponse(w, protocol, "Inspected the sources.", nil, true)
				default:
					t.Error("unexpected continuation")
					http.Error(w, "extra request", http.StatusBadRequest)
				}
			}))
			sendGoal(t, core, "Set a goal to inspect local sources")
			before, _ := core.Snapshot(t.Context())
			state := waitSubagentState(t, core, runsFinished, before.Sessions[0].ID)
			g := state.Sessions[0].Goal
			if calls.Load() != 5 || g == nil || g.Status != contracts.GoalComplete || g.ActiveSince != nil || g.TokensUsed != 24 || g.TokenBudget == nil || *g.TokenBudget != 1000 {
				t.Fatalf("calls=%d, goal=%+v, runs=%+v", calls.Load(), g, state.Runs)
			}
		})
	}
}

func TestGoalBudgetEditRestartAndResume(t *testing.T) {
	var calls atomic.Int32
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			goalResponse(w, model.Chat, "", &model.Call{ID: "create", Name: "create_goal", Arguments: `{"objective":"Inspect local sources","token_budget":5}`}, true)
		case 2:
			goalResponse(w, model.Chat, "First part ready.", nil, true)
		case 3:
			if !strings.Contains(stringMustRequest(t, r), "budget reached") {
				t.Error("budget wrap-up context missing")
			}
			goalResponse(w, model.Chat, "Reached the budget.", nil, true)
		case 4:
			if !strings.Contains(stringMustRequest(t, r), "Check local config") {
				t.Error("edited objective missing")
			}
			goalResponse(w, model.Chat, "", &model.Call{ID: "finish", Name: "update_goal", Arguments: `{"status":"complete"}`}, true)
		case 5:
			goalResponse(w, model.Chat, "Done", nil, true)
		default:
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	}))
	sendGoal(t, core, "Create a goal to inspect local sources")
	before, _ := core.Snapshot(t.Context())
	sid := before.Sessions[0].ID
	state := waitSubagentState(t, core, runsFinished, sid)
	g := state.Sessions[0].Goal
	if g == nil || g.Status != contracts.GoalBudgetLimited || g.TokensUsed != 8 || calls.Load() != 3 {
		t.Fatalf("calls=%d goal=%+v", calls.Load(), g)
	}
	resume := contracts.UpdateGoal{Action: contracts.GoalResume, SessionID: sid, ID: g.ID}
	if err := resume.Apply(t.Context(), core); err == nil {
		t.Fatal("resumed with depleted budget")
	}
	edit := contracts.UpdateGoal{Action: contracts.GoalEdit, SessionID: sid, ID: g.ID, GoalEdit: &contracts.GoalEditInput{Objective: "Check local config", ExpectedRevision: g.Revision, TokenBudget: new(int64(400))}}
	home := filepath.Dir(core.storage.ConfigDirectory())
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openStoredCore(t, home)
	defer reopened.Close()
	state, err := reopened.Snapshot(t.Context(), sid)
	if err != nil || len(state.Sessions) != 1 || state.Sessions[0].ID != sid {
		t.Fatalf("reopen session %q: %v, got %d sessions", sid, err, len(state.Sessions))
	}
	if g := state.Sessions[0].Goal; g == nil || g.Status != contracts.GoalBudgetLimited || calls.Load() != 3 {
		t.Fatalf("reopened goal=%+v, calls=%d", g, calls.Load())
	}
	if err := edit.Apply(t.Context(), reopened); err != nil {
		t.Fatal(err)
	}
	state = waitSubagentState(t, reopened, runsFinished, sid)
	if err := edit.Apply(t.Context(), reopened); err == nil {
		t.Fatal("accepted stale revision")
	}
	if state.Sessions[0].Goal.Status != contracts.GoalComplete || calls.Load() != 5 {
		t.Fatal(state.Sessions[0].Goal)
	}
}

func stringMustRequest(t *testing.T, r *http.Request) string {
	t.Helper()
	var body json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Error(err)
	}
	return string(body)
}

func TestGoalInterruptionRequiresExplicitResume(t *testing.T) {
	var calls atomic.Int32
	entered := make(chan struct{})
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = stringMustRequest(t, r)
		switch calls.Add(1) {
		case 1:
			close(entered)
			select {
			case <-r.Context().Done():
			case <-time.After(20 * time.Second):
				t.Error("request did not stop")
			}
		case 2:
			goalResponse(w, model.Chat, "", &model.Call{ID: "block", Name: "update_goal", Arguments: `{"status":"blocked"}`}, true)
		default:
			goalResponse(w, model.Chat, "External blocker.", nil, true)
		}
	}))
	sendGoal(t, core, "/goal Verify the project")
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("no request")
	}
	state, _ := core.Snapshot(t.Context())
	sid := state.Sessions[0].ID
	if err := core.StopMessage(t.Context(), contracts.StopMessage{SessionID: sid, RunID: contracts.ActiveRunID(state, sid)}); err != nil {
		t.Fatal(err)
	}
	state = waitSubagentState(t, core, runsFinished, sid)
	if state.Sessions[0].Goal.Status != contracts.GoalPaused || calls.Load() != 1 {
		t.Fatal(state.Sessions[0].Goal)
	}
	if err := core.RetryMessage(t.Context(), contracts.RetryMessage{SessionID: sid, RunID: contracts.RetryableRunID(state, sid)}); err != nil {
		t.Fatal(err)
	}
	state = waitSubagentState(t, core, runsFinished, sid)
	if state.Sessions[0].Goal.Status != contracts.GoalBlocked || calls.Load() != 3 {
		t.Fatal(state.Sessions[0].Goal)
	}
}
