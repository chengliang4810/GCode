package accounting

import (
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func metricsRequest(turn, providerID, provider, modelID string, usage model.Usage, decode time.Duration) Attempt {
	return Attempt{
		TurnID:         turn,
		ProviderID:     providerID,
		ProviderName:   provider,
		ModelID:        modelID,
		Usage:          usage,
		DecodeDuration: decode,
	}
}

func finishedAt(start time.Time, duration time.Duration) *time.Time {
	end := start.Add(duration)
	return &end
}

func TestOwnScopesTurnsMaintenanceAndModels(t *testing.T) {
	start := time.Date(2026, 11, 12, 23, 59, 59, 0, time.UTC)
	messages := []contracts.Message{
		{
			SessionID: "main", TurnID: "turn-1", Role: "assistant", ModelID: "p/m",
			Blocks: []contracts.Block{
				{ID: "call", Kind: "toolCall", Tool: &contracts.ToolCall{ID: "tool", StartedAt: start}},
				{ID: "result", Kind: "toolResult", Tool: &contracts.ToolCall{ID: "tool", FinishedAt: finishedAt(start, 2*time.Second)}},
			},
		},
		{SessionID: "main", TurnID: "turn-2", Role: "assistant", ModelID: "p/m"},
		// This copied transcript belongs to another session and cannot affect
		// the main session's own tool totals.
		{SessionID: "child", TurnID: "turn-1", Role: "assistant", ModelID: "p/m", Blocks: []contracts.Block{{Tool: &contracts.ToolCall{ID: "copied", StartedAt: start, FinishedAt: finishedAt(start, time.Hour)}}}},
	}
	requests := []Attempt{
		metricsRequest("turn-1", "p", "Provider", "m", model.Usage{Known: true, OutputKnown: true, Input: 10, Output: 4}, time.Second),
		metricsRequest("turn-1", "p", "Provider", "m", model.Usage{OutputKnown: true, Output: 2}, 2*time.Second),
		metricsRequest("", "naming", "Naming", "m", model.Usage{Known: true}, time.Second),
		metricsRequest("turn-2", "q", "Other", "m2", model.Usage{Known: true, OutputKnown: true, Input: 3, Output: 1}, time.Second),
	}
	runs := []contracts.Run{
		{ID: "turn-1", SessionID: "main", Status: "completed", StartedAt: start, FinishedAt: finishedAt(start, 5*time.Second)},
		{ID: "turn-2", SessionID: "main", Status: "completed", StartedAt: start.Add(10 * time.Second), FinishedAt: finishedAt(start, 12*time.Second)},
		{ID: "turn-1", SessionID: "other", Status: "completed", StartedAt: start, FinishedAt: finishedAt(start, time.Hour)},
	}

	turn := measureScope("main", "turn-1", messages, requests, runs)
	if turn.Totals.Requests != 2 || turn.Totals.UnknownUsage != 1 || turn.Totals.Input != 10 || turn.Totals.Output != 6 {
		t.Fatalf("turn totals = %+v", turn.Totals)
	}
	if turn.Turns != 1 || turn.GenerationDuration != 3*time.Second || turn.ToolDuration != 2*time.Second {
		t.Fatalf("turn detail = %+v", turn)
	}
	if len(turn.Models) != 1 || turn.Models[0].Totals.Requests != 2 || turn.WallDuration != 5*time.Second {
		t.Fatalf("turn models/wall = %+v", turn)
	}

	total := measureScope("main", "", messages, requests, runs)
	if total.Totals.Requests != 4 || total.Turns != 2 || total.GenerationDuration != 5*time.Second {
		t.Fatalf("session totals = %+v", total)
	}
	if total.ToolDuration != 2*time.Second || total.WallDuration != 7*time.Second || !total.WallKnown {
		t.Fatalf("session tool/wall = %+v", total)
	}
	if len(total.Models) != 3 || total.Models[0].ProviderID != "p" || total.Models[1].ProviderID != "naming" || total.Models[2].ProviderID != "q" {
		t.Fatalf("session model order = %+v", total.Models)
	}
}

func TestOwnUnrecordedRequiresOwnedRunAndAssistantModel(t *testing.T) {
	start := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	runs := []contracts.Run{{ID: "missing", SessionID: "main", Status: "completed", StartedAt: start, FinishedAt: finishedAt(start, time.Second)}}
	messages := []contracts.Message{
		{SessionID: "main", TurnID: "missing", Role: "assistant", ModelID: "p/m"},
		{SessionID: "fork", TurnID: "missing", Role: "assistant", ModelID: "p/m"},
	}
	if got := measureScope("main", "", messages, nil, runs); !got.Totals.Unrecorded {
		t.Fatal("owned run with assistant model text was not marked unrecorded")
	}
	if got := measureScope("fork", "", messages, nil, runs); got.Totals.Unrecorded || got.Totals.Requests != 0 {
		t.Fatalf("copied text without owned run affected accounting: %+v", got)
	}
	if got := measureScope("fork", "missing", messages, nil, runs); got.ToolDuration != 0 || got.Activity != (contracts.ActivitySummary{}) {
		t.Fatalf("turn-scoped copied text affected accounting: %+v", got)
	}
	withoutModel := []contracts.Message{{SessionID: "main", TurnID: "missing", Role: "assistant"}}
	if got := measureScope("main", "", withoutModel, nil, runs); got.Totals.Unrecorded {
		t.Fatal("assistant message without model identity was treated as missing accounting")
	}
}

func TestOwnKnownZeroUnknownAndActiveElapsed(t *testing.T) {
	start := time.Date(2026, 11, 12, 23, 59, 59, 0, time.UTC)
	run := contracts.Run{ID: "turn", SessionID: "main", Status: "running", StartedAt: start}
	requests := []Attempt{
		metricsRequest("turn", "p", "Provider", "m", model.Usage{Known: true}, 0),
		metricsRequest("turn", "p", "Provider", "m", model.Usage{}, 0),
	}
	got := measureScope("main", "turn", nil, requests, []contracts.Run{run})
	if !got.WallKnown || got.WallDuration != 0 {
		t.Fatalf("active wall state = %+v", got)
	}
	if got.Totals.Requests != 2 || got.Totals.UnknownUsage != 1 || got.Totals.Input != 0 || got.Totals.Output != 0 {
		t.Fatalf("known zero/unknown totals = %+v", got.Totals)
	}
	if elapsed, known := got.Elapsed(start.Add(2 * time.Second)); !known || elapsed != 2*time.Second {
		t.Fatalf("active elapsed = %v, known=%v", elapsed, known)
	}
}

func TestIndependentSessionWallTime(t *testing.T) {
	start := time.Date(2026, 11, 12, 7, 0, 0, 0, time.UTC)
	runs := []contracts.Run{
		{SessionID: "parent", ID: "first", StartedAt: start, FinishedAt: finishedAt(start, 10*time.Second)},
		{SessionID: "child", ID: "child", StartedAt: start.Add(time.Second), FinishedAt: finishedAt(start, 6*time.Second)},
		{SessionID: "parent", ID: "interrupted", StartedAt: start.Add(15 * time.Second), DurationMS: 500},
		{SessionID: "parent", ID: "active", StartedAt: start.Add(20 * time.Second), Status: contracts.RunStatusRunning},
	}
	now := start.Add(22 * time.Second)
	parent, details := Measure("parent", nil, nil, runs)
	if elapsed, known := parent.Elapsed(now); !known || elapsed != 12500*time.Millisecond || len(details) != 3 {
		t.Fatalf("parent elapsed=%s details=%v", elapsed, details)
	}
	child, _ := Measure("child", nil, nil, runs)
	if elapsed, known := child.Elapsed(now); !known || elapsed != 5*time.Second {
		t.Fatalf("child elapsed=%s", elapsed)
	}
}

func measureScope(sessionID, turnID string, messages []contracts.Message, requests []Attempt, runs []contracts.Run) contracts.ExecutionMetrics {
	if turnID == "" {
		own, _ := Measure(sessionID, messages, requests, runs)
		return own
	}
	var selected []Attempt
	for _, r := range requests {
		if r.TurnID == turnID {
			selected = append(selected, r)
		}
	}
	var executions []contracts.Run
	for _, r := range runs {
		if r.ID == turnID {
			executions = append(executions, r)
		}
	}
	own, _ := Measure(sessionID, messages, selected, executions)
	return own
}

func TestHookActivityIncludedWithoutCountingFinalText(t *testing.T) {
	messages := []contracts.Message{
		{Role: "assistant", TurnID: "one", Blocks: []contracts.Block{{Kind: "hook", Hook: &contracts.HookRecord{}}, {Kind: "text", Text: "reply"}}},
		{Role: "assistant", TurnID: "two", Blocks: []contracts.Block{{Kind: "hook", Hook: &contracts.HookRecord{}}}},
	}
	all, turns := Measure("s", messages, nil, []contracts.Run{{SessionID: "s", ID: "one"}, {SessionID: "s", ID: "two"}})
	if all.Activity.Hooks != 2 || all.Activity.Notes != 0 || turns["one"].Activity.Hooks != 1 || turns["two"].Activity.Hooks != 1 {
		t.Fatalf("hook activity: %+v, %+v", all.Activity, turns)
	}
}
