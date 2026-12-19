package desktop

import (
	"gcode/internal/contracts"
	"net/http"
	"testing"
)

func TestOpeningAFailedConversationAcknowledgesItsFailure(t *testing.T) {
	a := failureApp(t)
	failed := failedConversation(t, a)
	a.setSelectedSession(failed.ID, false)
	if status := conversationStatus(t, a, failed.ID); status != contracts.Idle {
		t.Fatalf("a seen failure stayed %s", status)
	}
	snapshot := desktopSnapshot(t, a.service, failed.ID)
	for _, session := range snapshot.Sessions {
		if session.ID == failed.ID && session.Status == contracts.Idle {
			return
		}
	}
	t.Fatal("the core did not acknowledge the failure")
}

func TestFailureOnScreenIsAcknowledgedOnce(t *testing.T) {
	a := failureApp(t)
	failed := failedConversation(t, a)
	a.sessionID = failed.ID
	a.acknowledgeVisibleFailures()
	if status := conversationStatus(t, a, failed.ID); status != contracts.Idle {
		t.Fatalf("a visible failure stayed %s", status)
	}
	revision := desktopSnapshot(t, a.service).Revision
	a.acknowledgeVisibleFailures()
	if desktopSnapshot(t, a.service).Revision != revision {
		t.Fatal("repeated acknowledgement wrote an extra state change")
	}
}

func TestUnseenFailureKeepsItsMarker(t *testing.T) {
	a := failureApp(t)
	failed := failedConversation(t, a)
	for _, session := range a.state.Sessions {
		if session.ID != failed.ID {
			a.sessionID = session.ID
			break
		}
	}
	a.acknowledgeVisibleFailures()
	if status := conversationStatus(t, a, failed.ID); status != contracts.Errored {
		t.Fatalf("an unseen failure became %s", status)
	}
}

func failureApp(t *testing.T) *App {
	t.Helper()
	a := projectApp(t, t.TempDir(), func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Unavailable model", http.StatusBadRequest)
	})
	id := a.state.Sessions[0].ID
	desktopExecute(t, a.service, contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{SessionID: id, Text: "Open this model"}})
	a.apply(awaitDesktopSnapshot(t, a.service, id, func(s contracts.Snapshot) bool {
		for _, session := range s.Sessions {
			if session.ID == id {
				return session.Status == contracts.Errored
			}
		}
		return false
	}))
	return a
}

func failedConversation(t *testing.T, a *App) contracts.Session {
	t.Helper()
	for _, session := range a.state.Sessions {
		if session.Status == contracts.Errored {
			return session
		}
	}
	t.Fatal("no failed conversation")
	return contracts.Session{}
}

func conversationStatus(t *testing.T, a *App, id string) contracts.SessionStatus {
	t.Helper()
	for _, session := range a.state.Sessions {
		if session.ID == id {
			return session.Status
		}
	}
	t.Fatalf("conversation %s is missing", id)
	return contracts.Idle
}
