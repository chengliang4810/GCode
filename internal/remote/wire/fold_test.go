package wire

import (
	"encoding/json"
	"errors"
	"testing"

	"gcode/internal/contracts"
)

func foldFixture() contracts.Snapshot {
	return contracts.Snapshot{
		Revision:       10,
		Files:          []contracts.File{{ID: "f1", Path: "a.go"}},
		AutomationRuns: []contracts.AutomationRun{{ID: "ar1", AutomationID: "a1"}},
		Sessions:       []contracts.Session{{ID: "s1", Title: "Held"}},
	}
}

func TestFoldEventPatchMergesAndAdvancesRevision(t *testing.T) {
	held := foldFixture()
	sessions, _ := json.Marshal([]contracts.Session{{ID: "s9", Title: "Patched"}})
	next, changed, err := contracts.FoldEvent(held, contracts.Event{Update: &PatchSet{
		Revision: 11,
		Domains:  []DomainPatch{{Domain: contracts.DomainSessions, Value: sessions}},
	}})
	if err != nil || !changed {
		t.Fatalf("fold = %v, %v", changed, err)
	}
	if next.Revision != 11 || len(next.Sessions) != 1 || next.Sessions[0].ID != "s9" {
		t.Fatalf("patch was not applied: %+v", next)
	}
	if held.Revision != 10 || held.Sessions[0].ID != "s1" {
		t.Fatalf("fold mutated the held state: %+v", held)
	}
	if len(next.Files) != 1 || next.Files[0].ID != "f1" {
		t.Fatalf("patch cleared an unnamed collection: %+v", next.Files)
	}
}

func TestFoldEventStalePatchIsNoChange(t *testing.T) {
	held := foldFixture()
	next, changed, err := contracts.FoldEvent(held, contracts.Event{Update: &PatchSet{Revision: 10}})
	if err != nil || changed {
		t.Fatalf("stale fold = %v, %v", changed, err)
	}
	if next.Revision != 10 || len(next.Sessions) != 1 || next.Sessions[0].ID != "s1" {
		t.Fatalf("stale patch changed state: %+v", next)
	}
}

func TestFoldEventUnknownDomainKeepsHeldState(t *testing.T) {
	held := foldFixture()
	sessions, _ := json.Marshal([]contracts.Session{{ID: "s9"}})
	next, changed, err := contracts.FoldEvent(held, contracts.Event{Update: &PatchSet{
		Revision: 11,
		Domains: []DomainPatch{
			{Domain: contracts.DomainSessions, Value: sessions},
			{Domain: "not-a-section", Value: json.RawMessage(`[]`)},
		},
	}})
	if !errors.Is(err, ErrUnknownDomain) || changed {
		t.Fatalf("unknown domain = %v, %v", changed, err)
	}
	if next.Revision != 10 || next.Sessions[0].ID != "s1" {
		t.Fatalf("a rejected patch changed state: %+v", next)
	}
}
