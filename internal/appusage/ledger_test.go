package appusage

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestUsageRunsDropsNonUsagePayloads(t *testing.T) {
	runs, changed := updateRuns(nil, []contracts.Run{{
		RequestID:    "request",
		ID:           "run",
		SessionID:    "session",
		Status:       "completed",
		FinishReason: "stop",
		Error:        "sensitive run error",
		DurationMS:   1250,
		Summary:      contracts.ActivitySummary{ToolCalls: 9, Commands: 3},
		StartedAt:    time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC),
	}}, map[string]bool{"session": true}, map[string]bool{"session": true})
	if !changed || len(runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(runs))
	}
	projected := runs[0]
	if projected.ID != "run" || projected.SessionID != "session" || projected.Status != "completed" || projected.DurationMS != 1250 {
		t.Fatalf("projected run = %+v", projected)
	}
	if projected.RequestID != "" || projected.Error != "" || projected.FinishReason != "" ||
		projected.Summary != (contracts.ActivitySummary{}) || !projected.StartedAt.IsZero() || projected.FinishedAt != nil {
		t.Fatalf("non-usage run payload survived: %+v", projected)
	}
	encoded, err := json.Marshal(runs)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encoded, []byte("sensitive run error")) {
		t.Fatalf("run JSON retained an error payload: %s", encoded)
	}
}

func TestLedgerRetainsUnloadedRunsAndRemovesDeletedAndReplacedRuns(t *testing.T) {
	saved := []contracts.Run{{SessionID: "a", ID: "first"}, {SessionID: "b", ID: "offline"}, {SessionID: "a", ID: "older"}, {SessionID: "c", ID: "deleted"}}
	original := slices.Clone(saved)
	a := contracts.Run{SessionID: "a", ID: "first", DurationMS: 175}
	d := contracts.Run{SessionID: "d", ID: "new"}
	valid := map[string]bool{"a": true, "b": true, "d": true}
	dirty := map[string]bool{"a": true, "d": true}
	current := []contracts.Run{d, a}
	projected, changed := updateRuns(saved, current, valid, dirty)
	if !changed || !slices.Equal(projected, []contracts.Run{a, saved[1], d}) || !slices.Equal(saved, original) {
		t.Fatalf("previous=%+v, next=%+v changed=%v", saved, projected, changed)
	}
	if _, changed = updateRuns(projected, current, valid, dirty); changed {
		t.Fatal("a second refresh rebuilt the ledger")
	}
}
