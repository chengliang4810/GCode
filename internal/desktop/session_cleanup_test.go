package desktop

import (
	"slices"
	"testing"

	"gcode/internal/contracts"
)

func TestDeletedSessionReclaimsUIStateWithoutClearingOtherDrafts(t *testing.T) {
	for _, selected := range []bool{false, true} {
		t.Run(map[bool]string{false: "unselected", true: "selected"}[selected], func(t *testing.T) {
			a := testApp(t)
			removed := a.state.Sessions[0].ID
			kept := a.state.Sessions[1].ID
			a.draft = "canvas draft"
			a.selectSession(kept)
			a.draft = "kept"
			a.selectSession(removed)
			a.draft = "removed"
			if !selected {
				a.selectSession(kept)
			}
			a.goalEditor(removed).draft = "remove private draft"
			a.goalEditor(kept).draft = "keep private draft"
			a.sideComposer(removed).Draft = "removed side draft"
			a.sideComposer(kept).Draft = "kept side draft"
			a.questionForms = map[string]*questionFormState{"main:" + removed: {}, "side:" + kept: {}}
			a.todoPanels = map[string]*todoPanelState{"side:" + removed: {}, "main:" + kept: {}}
			a.expanded["group:pinned"] = true
			snapshot := contracts.CloneSnapshot(a.state)
			snapshot.Revision++
			snapshot.Sessions = slices.DeleteFunc(snapshot.Sessions, func(s contracts.Session) bool { return s.ID == removed })
			a.apply(snapshot)
			a.pruneSessionUIState() // Reconciliation must be idempotent.
			if a.goalEditors[removed] != nil || a.sideComposers[removed] != nil ||
				a.questionForms["main:"+removed] != nil || a.todoPanels["side:"+removed] != nil {
				t.Fatal("deleted session retained composer or editor state")
			}
			if _, ok := a.drafts[removed]; ok {
				t.Fatal("deleted session retained a draft")
			}
			if _, ok := a.sessionStates[removed]; ok || a.sessionStates[a.sessionID].Draft != "" {
				t.Fatal("deleted or active draft retained a parked copy")
			}
			if a.goalEditors[kept].draft != "keep private draft" || a.sideComposers[kept].Draft != "kept side draft" ||
				a.draftContent(kept, nil).text != "kept" || a.draftContent("", nil).text != "canvas draft" ||
				a.questionForms["side:"+kept] == nil || a.todoPanels["main:"+kept] == nil ||
				!a.expanded["group:pinned"] {
				t.Fatal("cleanup discarded another session or global UI state")
			}
		})
	}
}

func TestSessionUICleanupUsesOnlyAcceptedSessionIdentities(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.goalEditor(firstID).draft = "keep"
	older := contracts.CloneSnapshot(a.state)
	older.Revision--
	older.Sessions = nil
	a.apply(older)
	if a.goalEditors[firstID] == nil {
		t.Fatal("ignored stale snapshot removed UI state")
	}
	archived := contracts.CloneSnapshot(a.state)
	archived.Revision++
	for i := range archived.Sessions {
		if archived.Sessions[i].ID == firstID {
			archived.Sessions[i].Archived = true
		}
	}
	archived.Messages = nil // Unloading a body is not deleting the session.
	a.apply(archived)
	if a.goalEditors[firstID] == nil || a.goalEditors[firstID].draft != "keep" {
		t.Fatal("archiving or unloading discarded the draft")
	}
}
