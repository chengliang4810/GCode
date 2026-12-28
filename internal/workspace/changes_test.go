package workspace

import (
	"testing"

	"gcode/internal/contracts"
)

func TestNetChangeProjectionRetainsIdentityAcrossTurns(t *testing.T) {
	var state contracts.Snapshot
	session := contracts.Session{ID: "session"}
	record := func(change contracts.Change) {
		plans := PlanChanges(state.Changes, session.ID, []contracts.Change{change})
		plans.Compute()
		plans.Apply(&state, session)
	}
	record(contracts.Change{ID: "first-call", SessionID: session.ID, Path: "file.go", Status: "modified", OldContent: "a\n", NewContent: "b\n"})
	callLocal := contracts.Change{ID: "second-call", SessionID: session.ID, Path: "file.go", Status: "modified", OldContent: "b\n", NewContent: "c\n"}
	record(callLocal)
	if len(state.Changes) != 1 || state.Changes[0].ID != "first-call" || state.Changes[0].OldContent != "a\n" || state.Changes[0].NewContent != "c\n" {
		t.Fatalf("net projection lost identity/baseline: %+v", state.Changes)
	}
	if callLocal.ID != "second-call" || callLocal.OldContent != "b\n" {
		t.Fatal("aggregation changed call-local historical diff")
	}
}

func TestNetChangePlansRejectAChangedPriorProjection(t *testing.T) {
	state := contracts.Snapshot{Changes: []contracts.Change{{ID: "stable", SessionID: "session", Path: "file", Status: "modified", OldContent: "start", NewContent: "first"}}}
	plans := PlanChanges(state.Changes, "session", []contracts.Change{{ID: "call", SessionID: "session", Path: "file", Status: "modified", OldContent: "first", NewContent: "final"}})
	plans.Compute()
	state.Changes[0].NewContent = "concurrent edit"
	if plans.Current(state.Changes, "session") {
		t.Fatal("prepared net diff accepted a stale prior body")
	}
}

func TestNetChangePlansTrackAvailabilityEvenForEmptyBodies(t *testing.T) {
	deleted := contracts.Change{ID: "delete", SessionID: "s", Path: "file", Status: "deleted", ContentUnavailable: true}
	added := contracts.Change{ID: "create", SessionID: "s", Path: "file", Status: "added"}
	plans := PlanChanges([]contracts.Change{deleted}, "s", []contracts.Change{added})
	plans.Compute()
	known := deleted
	known.ContentUnavailable = false
	if plans.Current([]contracts.Change{known}, "s") {
		t.Fatal("an unavailable baseline and a known empty file are different revisions")
	}
	state := contracts.Snapshot{Changes: []contracts.Change{deleted, added}}
	plans = PlanChanges(state.Changes, "s", []contracts.Change{known})
	plans.Compute()
	plans.Apply(&state, contracts.Session{ID: "s"})
	if len(state.Changes) != 1 || state.Changes[0].Status != "deleted" || !state.Changes[0].ContentUnavailable {
		t.Fatal("recreating an existing path did not preserve the original baseline")
	}
}

func TestNetChangeProjectionCoalescesAllChangesForTheTouchedPath(t *testing.T) {
	state := contracts.Snapshot{Changes: []contracts.Change{
		{ID: "first", SessionID: "s", Path: "file", Status: "modified", OldContent: "a", NewContent: "b"},
		{ID: "second", SessionID: "s", Path: "file", Status: "modified", OldContent: "b", NewContent: "c"},
	}}
	plans := PlanChanges(state.Changes, "s", []contracts.Change{{ID: "latest", SessionID: "s", Path: "file", Status: "modified", OldContent: "c", NewContent: "d"}})
	plans.Compute()
	plans.Apply(&state, contracts.Session{ID: "s"})
	if len(state.Changes) != 1 || state.Changes[0].ID != "first" || state.Changes[0].OldContent != "a" || state.Changes[0].NewContent != "d" {
		t.Fatalf("path projection retained an obsolete tail: %+v", state.Changes)
	}
}

func TestChangesOnlyUpdateLoadedFilesInTheMatchingCheckout(t *testing.T) {
	root := t.TempDir()
	state := contracts.Snapshot{Projects: []contracts.Project{{ID: "p", Path: root}}, Files: []contracts.File{
		{ProjectID: "p", Path: "a", Content: "original", Loaded: true},
		{ProjectID: "p", Path: "large", Content: "original", Loaded: true},
	}}
	session := contracts.Session{ID: "s", ProjectID: "p", CWD: t.TempDir()}
	changes := []contracts.Change{
		{SessionID: "s", Path: "a", Status: "modified", OldContent: "original", NewContent: "changed"},
		{SessionID: "s", Path: "large", Status: "modified", ContentUnavailable: true},
	}
	plans := PlanChanges(state.Changes, session.ID, changes)
	plans.Compute()
	plans.Apply(&state, session)
	if state.Files[0].Content != "original" {
		t.Fatal("a separate checkout modified the main editor")
	}
	session.CWD = root
	plans = PlanChanges(state.Changes, session.ID, changes)
	plans.Compute()
	plans.Apply(&state, session)
	if state.Files[0].Content != "changed" || state.Files[0].Version != contracts.FileVersion([]byte("changed")) {
		t.Fatal("main editor not updated")
	}
	if state.Files[1].Content != "original" {
		t.Fatal("missing file content cleared the editor")
	}
	if len(state.Changes) != 2 {
		t.Fatal(state.Changes)
	}
}
