package engine

import (
	"testing"

	"gcode/internal/contracts"
)

func TestNetChangeProjectionRetainsIdentityAcrossTurns(t *testing.T) {
	core := &Engine{}
	session := contracts.Session{ID: "session"}
	record := func(change contracts.Change) {
		plans := core.netChangePlansLocked(session.ID, []contracts.Change{change})
		for i := range plans {
			plans[i].compute()
		}
		core.installNetChangesLocked(session, plans)
	}
	record(contracts.Change{ID: "first-call", SessionID: session.ID, Path: "file.go", Status: "modified", OldContent: "a\n", NewContent: "b\n"})
	callLocal := contracts.Change{ID: "second-call", SessionID: session.ID, Path: "file.go", Status: "modified", OldContent: "b\n", NewContent: "c\n"}
	record(callLocal)
	if len(core.state.Changes) != 1 || core.state.Changes[0].ID != "first-call" || core.state.Changes[0].OldContent != "a\n" || core.state.Changes[0].NewContent != "c\n" {
		t.Fatalf("net projection lost identity/baseline: %+v", core.state.Changes)
	}
	if callLocal.ID != "second-call" || callLocal.OldContent != "b\n" {
		t.Fatal("aggregation changed call-local historical diff")
	}
}

func TestNetChangePlansRejectAChangedPriorProjection(t *testing.T) {
	core := &Engine{state: contracts.Snapshot{Changes: []contracts.Change{{ID: "stable", SessionID: "session", Path: "file", Status: "modified", OldContent: "start", NewContent: "first"}}}}
	plans := core.netChangePlansLocked("session", []contracts.Change{{ID: "call", SessionID: "session", Path: "file", Status: "modified", OldContent: "first", NewContent: "final"}})
	for i := range plans {
		plans[i].compute()
	}
	core.state.Changes[0].NewContent = "concurrent edit"
	if core.netChangePlansCurrentLocked("session", plans) {
		t.Fatal("prepared net diff accepted a stale prior body")
	}
}

func TestNetChangeProjectionCoalescesAllChangesForTheTouchedPath(t *testing.T) {
	core := &Engine{state: contracts.Snapshot{Changes: []contracts.Change{
		{ID: "first", SessionID: "s", Path: "file", Status: "modified", OldContent: "a", NewContent: "b"},
		{ID: "second", SessionID: "s", Path: "file", Status: "modified", OldContent: "b", NewContent: "c"},
	}}}
	plans := core.netChangePlansLocked("s", []contracts.Change{{ID: "latest", SessionID: "s", Path: "file", Status: "modified", OldContent: "c", NewContent: "d"}})
	for i := range plans {
		plans[i].compute()
	}
	core.installNetChangesLocked(contracts.Session{ID: "s"}, plans)
	if len(core.state.Changes) != 1 || core.state.Changes[0].ID != "first" || core.state.Changes[0].OldContent != "a" || core.state.Changes[0].NewContent != "d" {
		t.Fatalf("path projection retained an obsolete tail: %+v", core.state.Changes)
	}
}
