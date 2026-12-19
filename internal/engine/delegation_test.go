package engine

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestSubagentBatchRunsInParallelAtConfiguredLimit(t *testing.T) {
	both := make(chan struct{})
	var parents, children, active atomic.Int32
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := stringMustRequest(t, r)
		if !strings.Contains(raw, "Subagent task instructions:") {
			switch parents.Add(1) {
			case 1:
				subagentCall(w, `{"tasks":[{"agent":"Explore","task":"alpha"},{"agent":"Plan","task":"beta"},{"agent":"general-purpose","task":"gamma"}]}`)
			case 2:
				a, b, c := strings.Index(raw, "alpha-done"), strings.Index(raw, "beta-done"), strings.Index(raw, "gamma-done")
				if a < 0 || b <= a || c <= b {
					t.Error("results were missing or not in submission order")
				}
				subagentText(w, model.Chat, "All tasks complete.")
			default:
				t.Error("unexpected parent request")
				http.Error(w, "extra", 400)
			}
			return
		}
		if active.Add(1) > 2 {
			t.Error("exceeded configured subagent limit")
		}
		defer active.Add(-1)
		n := children.Add(1)
		if n == 2 {
			close(both)
		}
		select {
		case <-both:
		case <-time.After(10 * time.Second):
			t.Error("subagents ran serially")
		case <-r.Context().Done():
			return
		}
		for _, task := range []string{"alpha", "beta", "gamma"} {
			if strings.Contains(raw, `"`+task+`"`) {
				subagentText(w, model.Chat, task+"-done")
				return
			}
		}
		t.Error("child did not receive assignment")
		http.Error(w, "missing task", 400)
	}))
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.General.SubagentConcurrency = 2
	if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	sendGoal(t, core, "Inspect the project in parallel")
	state = waitSubagentState(t, core, runsFinished)
	if len(state.Runs) != 4 || parents.Load() != 2 || children.Load() != 3 {
		t.Fatalf("runs=%d parent=%d children=%d", len(state.Runs), parents.Load(), children.Load())
	}
	for _, session := range state.Sessions {
		if session.ParentSessionID != "" {
			continue
		}
		view, err := core.Snapshot(t.Context(), session.ID)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, message := range view.Messages[session.ID] {
			for _, block := range message.Blocks {
				if item := block.Subagent; item != nil {
					if item.Status != "completed" || item.Summary != item.Task+"-done" {
						t.Errorf("wrong child result: %+v", item)
					}
					seen[item.SessionID] = true
				}
			}
		}
		if len(seen) != 3 || session.RunningSubagents != 0 {
			t.Fatalf("lost child links: %v", seen)
		}
	}
}

func TestSubagentRejectsUnavailableChoiceBeforeExecution(t *testing.T) {
	for _, spec := range []string{
		`{"agent":"removed","task":"test"}`,
		`{"agent":"Explore","task":"a","tasks":[{"task":"b","agent":"Plan"}]}`,
		`{"tasks":[{"agent":"Explore","task":"a"},{"agent":"Plan","task":""}]}`,
		`{"agent":"worker","task":"missing model"}`,
		`{"agent":"Explore","task":"test","model":"other/provider"}`,
		`{"agent":"Explore","task":"test","run_in_background":"true"}`,
	} {
		t.Run(spec, func(t *testing.T) {
			var calls atomic.Int32
			core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = stringMustRequest(t, r)
				if calls.Add(1) == 1 {
					subagentCall(w, spec)
					return
				}
				subagentText(w, model.Chat, "Cannot delegate as requested.")
			}))
			s, _ := core.Snapshot(t.Context())
			s.Settings.Subagents = append(s.Settings.Subagents, contracts.SubagentProfile{ID: "worker", Name: "Worker", Description: "Review changes", Model: &contracts.ModelSelection{ModelID: "removed/model"}})
			if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &s.Settings}); err != nil {
				t.Fatal(err)
			}
			sendGoal(t, core, "Check delegation")
			state := waitSubagentState(t, core, runsFinished)
			if len(state.Sessions) != 1 || len(state.Runs) != 1 || calls.Load() != 2 {
				t.Fatalf("unexpected child launch: sessions=%d runs=%d calls=%d", len(state.Sessions), len(state.Runs), calls.Load())
			}
			sid := state.Sessions[0].ID
			state, _ = core.Snapshot(t.Context(), sid)
			for _, msg := range state.Messages[sid] {
				for _, b := range msg.Blocks {
					if b.Tool != nil && b.Tool.Name == "subagent" && b.Tool.IsError {
						return
					}
				}
			}
			t.Fatal("rejected call did not report an error")
		})
	}
}
