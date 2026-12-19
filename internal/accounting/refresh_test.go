package accounting

import (
	"reflect"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestRefreshTurnBucketsMatchIndependentOwnMetrics(t *testing.T) {
	start := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	state := contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "main"}, {ID: "other"}},
		Messages: map[string][]contracts.Message{"main": {
			{ID: "a", TurnID: "one", Role: "assistant", ModelID: "p/m"},
			{ID: "b", SessionID: "main", TurnID: "missing", Role: "assistant", ModelID: "p/m"},
			{ID: "copied", SessionID: "other", TurnID: "one", Role: "assistant", ModelID: "p/m"},
			{ID: "c", SessionID: "main", TurnID: "request-only", Role: "assistant", ModelID: "q/m"},
			{ID: "orphan", SessionID: "main", TurnID: "no-execution", Role: "assistant", ModelID: "q/m"},
		}},
		ModelRequests: []contracts.ModelRequest{
			metricsRequest("main", "one", "p", "P", "m", model.Usage{Known: true, Input: 10}, time.Second),
			metricsRequest("main", "", "p", "P", "naming", model.Usage{Known: true, Input: 2}, time.Second),
			metricsRequest("other", "one", "p", "P", "m", model.Usage{Known: true, Input: 999}, time.Second),
			metricsRequest("main", "request-only", "q", "Q", "m", model.Usage{Known: true, Input: 3}, time.Second),
		},
		Runs: []contracts.Run{
			{ID: "one", SessionID: "main", StartedAt: start, FinishedAt: finishedAt(start, time.Second), Status: "completed"},
			{ID: "missing", SessionID: "main", StartedAt: start.Add(time.Second), Status: "running"},
			{ID: "one", SessionID: "other", StartedAt: start, FinishedAt: finishedAt(start, time.Hour), Status: "completed"},
		},
	}
	wantOwn := measureScope("main", "", state.Messages["main"], state.ModelRequests, state.Runs)
	wantTurns := make(map[string]contracts.ExecutionMetrics)
	for _, turn := range []string{"one", "missing", "request-only"} {
		wantTurns[turn] = measureScope("main", turn, state.Messages["main"], state.ModelRequests, state.Runs)
	}
	Refresh(&state, []string{"main"})
	got := state.Metrics["main"]
	if !reflect.DeepEqual(got.Own, wantOwn) || !reflect.DeepEqual(got.OwnTurns, wantTurns) {
		t.Fatalf("bucketed metrics changed ownership or turn semantics:\ngot=%+v\nwant=%+v", got, wantTurns)
	}
}

func TestRefreshUsesSavedChildAndUnloadedAncestorSummaries(t *testing.T) {
	snapshot := contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "parent"}, {ID: "child", ParentSessionID: "parent", ParentRunID: "turn", SubagentType: "Explore"}},
		Messages: map[string][]contracts.Message{"parent": nil, "child": nil},
		ModelRequests: []contracts.ModelRequest{
			{ID: "parent-request", SessionID: "parent", TurnID: "turn", Usage: model.Usage{Known: true, Input: 100}},
			{ID: "child-request", SessionID: "child", TurnID: "child-turn", Usage: model.Usage{Known: true, Input: 20}},
		},
	}
	Refresh(&snapshot, []string{"child", "parent"})
	if snapshot.Metrics["parent"].Total.Totals.Input != 120 {
		t.Fatal("initial parent composition failed")
	}
	delete(snapshot.Messages, "parent")
	snapshot.ModelRequests = append(snapshot.ModelRequests, contracts.ModelRequest{ID: "child-request2", SessionID: "child", TurnID: "child-turn", Usage: model.Usage{Known: true, Input: 5}})
	Refresh(&snapshot, []string{"child"})
	if snapshot.Metrics["parent"].Total.Totals.Input != 125 || snapshot.Metrics["parent"].Turns["turn"].Totals.Input != 125 {
		t.Fatal("child update lost parent own summary")
	}
	if snapshot.Metrics["parent"].Own.Totals.Input != 100 {
		t.Fatal("unloaded parent summary was recomputed from absent raw records")
	}
	delete(snapshot.Messages, "child")
	snapshot.ModelRequests = nil
	Refresh(&snapshot, []string{"parent"})
	if snapshot.Metrics["parent"].Total.Totals.Input != 125 {
		t.Fatal("saved child summary was not sufficient")
	}
}

func TestRefreshKeepsParallelChildWallTimeUnionAndOwnAgentDuration(t *testing.T) {
	start := time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)
	end := start.Add(10 * time.Second)
	childEnd := start.Add(8 * time.Second)
	snapshot := contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "parent"}, {ID: "child", ParentSessionID: "parent", ParentRunID: "turn", SubagentType: "Explore"}},
		Messages: map[string][]contracts.Message{"parent": nil, "child": nil},
		Runs: []contracts.Run{
			{ID: "turn", SessionID: "parent", StartedAt: start, FinishedAt: &end, Status: "completed"},
			{ID: "child-turn", SessionID: "child", StartedAt: start.Add(2 * time.Second), FinishedAt: &childEnd, Status: "completed"},
		},
	}
	Refresh(&snapshot, []string{"parent", "child"})
	if duration, _ := snapshot.Metrics["parent"].Total.Elapsed(end); duration != 10*time.Second {
		t.Fatalf("parallel wall time duplicated: %v", duration)
	}
	if duration, _ := snapshot.Metrics["child"].Own.Elapsed(end); duration != 6*time.Second {
		t.Fatalf("agent own execution time changed: %v", duration)
	}
}
