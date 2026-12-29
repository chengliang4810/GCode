package desktop

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"

	"github.com/egoist/mygo/ui"
)

func sideSession(t *testing.T, a *App, id string) contracts.Session {
	t.Helper()
	for _, session := range a.state.Sessions {
		if session.ID == id {
			return session
		}
	}
	t.Fatalf("missing side session %s", id)
	return contracts.Session{}
}

func createSideSession(t *testing.T, a *App) contracts.Session {
	t.Helper()
	if a.sessionID == "" {
		a.selectSession(a.state.Sessions[0].ID)
	}
	desktopExecute(t, a.service, contracts.ForkSession{Action: contracts.ForkSideChat, SessionID: a.sessionID})
	a.apply(desktopSnapshot(t, a.service, a.sessionID))
	for _, session := range a.state.Sessions {
		if session.ParentSessionID == a.sessionID && session.SideChat {
			return session
		}
	}
	t.Fatal("side conversation was not created")
	return contracts.Session{}
}

func sideViewTester(t *testing.T) (*App, *ui.Tester, contracts.Session) {
	t.Helper()
	a := catalogApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.draft = "Preserve the central draft"
	child := createSideSession(t, a)
	a.workspace.OpenSession(child.ID)
	tt := ui.NewTesterWith(a.View, 1600, 1000, ui.TesterOptions{Now: time.Date(2026, 10, 28, 8, 0, 17, 0, time.UTC)})
	return a, tt, child
}

func TestSideComposerSendsToChildAndHandlesIME(t *testing.T) {
	a, tt, child := sideViewTester(t)
	holdDesktopJobs(t, a)
	mainCount, childCount := len(a.state.Messages[a.sessionID]), len(a.state.Messages[child.ID])
	if err := tt.Click("Message to " + child.Title); err != nil {
		t.Fatal(err)
	}
	tt.Compose("你好", 2)
	tt.Key(0, ui.KeyEnter)
	if len(queuedOperations[contracts.Operation](a)) != 0 {
		t.Fatal("IME composition Enter sent a message")
	}
	tt.Compose("", 0)
	tt.Type("Review the fixture fields")
	tt.Key(0, ui.KeyEnter)
	sent := queuedOperations[contracts.SendMessage](a)
	flushDesktopJobs(t, a)
	tt.Frame()
	if len(a.state.Messages[a.sessionID]) != mainCount || len(a.state.Messages[child.ID]) <= childCount {
		t.Fatal("side send reached the wrong conversation")
	}
	if a.draft != "Preserve the central draft" || a.sideComposer(child.ID).Draft != "" || a.sideComposer(child.ID).Pending != nil {
		t.Fatal("send lost central draft or failed to settle side draft")
	}
	if len(sent) != 1 {
		t.Fatalf("side sends: %d", len(sent))
	}
	request := sent[0]
	if request.SessionID != child.ID || request.ModelID != child.ModelID || request.ProjectID != child.ProjectID || request.Text != "Review the fixture fields" {
		t.Fatalf("side request ownership %+v", request)
	}
	if !tt.Focused("Message to " + child.Title) {
		t.Fatal("successful side send lost input focus")
	}
}

// The conversation and the pane share one composer line: the side strip
// reserves the same status strip the central composer carries below it.
func TestSideComposerSharesTheConversationComposerLine(t *testing.T) {
	_, tt, child := sideViewTester(t)
	main, ok := tt.Find("Send message")
	if !ok {
		t.Fatal("conversation send button missing")
	}
	side, ok := tt.Find("Send message to " + child.Title)
	if !ok {
		t.Fatal("side send button missing")
	}
	if delta := main.Y - side.Y; delta > 1 || delta < -1 {
		t.Fatalf("composers sit on different lines: conversation %+v, side %+v", main, side)
	}
}

func TestSideComposerRespectsSendShortcutModes(t *testing.T) {
	for _, test := range []struct {
		name, behavior string
		mods           ui.Modifiers
	}{
		{"shift enter", "shiftEnter", ui.Shift}, {"mod enter", "modEnter", ui.Cmd},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, tt, child := sideViewTester(t)
			a.state.Settings.General.SendBehavior = test.behavior
			tt.Frame()
			if err := tt.Click("Message to " + child.Title); err != nil {
				t.Fatal(err)
			}
			tt.Type("First line")
			before := len(a.state.Messages[child.ID])
			tt.Key(0, ui.KeyEnter)
			if len(a.state.Messages[child.ID]) != before || !strings.Contains(a.sideComposer(child.ID).Draft, "\n") {
				t.Fatal("plain Enter ignored multiline shortcut mode")
			}
			tt.Type("Second line")
			tt.Key(test.mods, ui.KeyEnter)
			if len(a.state.Messages[child.ID]) <= before {
				t.Fatal("configured shortcut did not send")
			}
		})
	}
}

func TestSideComposerFailureKeepsDraftAndRetry(t *testing.T) {
	a, tt, child := sideViewTester(t)
	holdDesktopJobs(t, a)
	if err := tt.Click("Message to " + child.Title); err != nil {
		t.Fatal(err)
	}
	tt.Type("Keep my side draft")
	tt.Key(0, ui.KeyEnter)
	finishQueued[contracts.SendMessage](t, a, errors.New("The request could not be completed."))
	state := a.sideComposer(child.ID)
	if state.Draft != "Keep my side draft" || state.Pending != nil || state.Failure == "" {
		t.Fatal("failed side send discarded its draft or stayed pending")
	}
	if a.errorText != "" || a.draft != "Preserve the central draft" {
		t.Fatal("side failure mutated central composer/dialog ownership")
	}
	a.jobs = nil
	tt.Frame()
	if err := tt.Click("Send message to " + child.Title); err != nil {
		t.Fatal(err)
	}
	if state.Draft != "" || state.Failure != "" {
		t.Fatal("retry did not settle the same side composer")
	}
}

func TestSideCompletionDoesNotEraseNewerDraftOrAttachment(t *testing.T) {
	a := testApp(t)
	child := createSideSession(t, a)
	state := a.sideComposer(child.ID)
	state.Draft = "Newer draft"
	state.Attachments = []contracts.Attachment{{ID: "submitted"}, {ID: "new"}}
	state.Pending = &sidePendingSend{RequestID: "request-1"}
	if a.sideCommandFinished(contracts.SendMessage{SessionID: child.ID, RequestID: "older-request"}, nil) {
		t.Fatal("stale request took current draft")
	}
	a.commandFinished(contracts.SendMessage{SessionID: child.ID, RequestID: "request-1"}, nil)
	if state.Draft != "Newer draft" || len(state.Attachments) != 2 || state.Attachments[0].ID != "submitted" || state.Attachments[1].ID != "new" || state.Pending != nil {
		t.Fatal("async send completion erased a later edit")
	}
}

func TestSideComposerStopAndEscapeOnlyTargetChild(t *testing.T) {
	a, tt, child := sideViewTester(t)
	snapshot := a.state
	snapshot.Settings.General.StopWithEscape = true
	snapshot.Sessions = slices.Clone(snapshot.Sessions)
	snapshot.Revision++
	for i := range snapshot.Sessions {
		if snapshot.Sessions[i].ID == child.ID || snapshot.Sessions[i].ID == a.sessionID {
			id := snapshot.Sessions[i].ID
			snapshot.Runs = append(snapshot.Runs, contracts.Run{ID: "active-" + id, SessionID: id, Status: contracts.RunStatusRunning})
			snapshot.Sessions[i].Status = contracts.Working
		}
	}
	a.apply(snapshot)
	holdDesktopJobs(t, a)
	tt.Frame()
	if err := tt.Click("Stop response in " + child.Title); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Message to " + child.Title); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if len(queuedOperations[contracts.Operation](a)) != 2 {
		t.Fatalf("stop commands %+v", queuedOperations[contracts.Operation](a))
	}
	for _, command := range queuedOperations[contracts.Operation](a) {
		if command, ok := command.(contracts.StopMessage); !ok || command.SessionID != child.ID || command.RunID != "active-"+child.ID {
			t.Fatalf("side stop leaked to central session: %+v", command)
		}
	}
}

func TestSideTabsKeepDraftAndReleaseHiddenFocus(t *testing.T) {
	a, tt, child := sideViewTester(t)
	secondID := a.state.Sessions[1].ID
	if err := tt.Click("Message to " + child.Title); err != nil {
		t.Fatal(err)
	}
	tt.Type("First tab draft")
	other := sideSession(t, a, secondID)
	a.workspace.OpenSession(other.ID)
	tt.Frame()
	if tt.Focused("Message to " + child.Title) {
		t.Fatal("hidden side input kept focus")
	}
	if err := tt.Click("Message to " + other.Title); err != nil {
		t.Fatal(err)
	}
	tt.Type("Second tab draft")
	a.workspace.OpenSession(child.ID)
	tt.Frame()
	if a.sideComposer(child.ID).Draft != "First tab draft" || a.sideComposer(other.ID).Draft != "Second tab draft" {
		t.Fatal("side drafts mixed across tabs")
	}
	a.workspace.CloseActive()
	tt.Frame()
	if tt.Focused("Message to " + child.Title) {
		t.Fatal("closed side input retained focus")
	}
	a.workspace.OpenSession(child.ID)
	tt.Frame()
	if err := tt.Click("Message to " + child.Title); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "First tab draft" {
		t.Fatalf("reopened native editor restored %q", tt.Clipboard())
	}

}

func TestSideNativePickerStagesOnlyChildAttachments(t *testing.T) {
	a, tt, child := sideViewTester(t)
	path := filepath.Join(t.TempDir(), "side-note.txt")
	if err := os.WriteFile(path, []byte("Inspect the schema"), 0600); err != nil {
		t.Fatal(err)
	}
	a.pickAttachmentFiles = func() ([]string, error) { return []string{path}, nil }
	if err := tt.Click("Attach files to " + child.Title); err != nil {
		t.Fatal(err)
	}
	state := a.sideComposer(child.ID)
	if len(state.Attachments) != 1 || state.Attachments[0].Name != "side-note.txt" || len(a.attachments) != 0 || state.Importing != 0 {
		t.Fatal("native picker staged attachment in wrong composer")
	}
	if err := tt.Click("Remove side attachment: side-note.txt"); err != nil {
		t.Fatal(err)
	}
	if len(state.Attachments) != 0 {
		t.Fatal("side attachment removal did not apply")
	}
}

func TestSideRunningSessionQueuesAndEditsItsOwnMessage(t *testing.T) {
	a := projectApp(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	a.selectSession(a.state.Sessions[1].ID)
	a.draft = "Preserve central draft"
	a.state.Settings.General.ActiveTurnSendBehavior = "follow-up"
	child := createSideSession(t, a)
	desktopExecute(t, a.service, contracts.SendMessage{SessionID: child.ID, Text: "Start review"})
	a.apply(desktopSnapshot(t, a.service, a.sessionID, child.ID))
	a.state.Settings.General.ActiveTurnSendBehavior = "follow-up"
	a.workspace.OpenSession(child.ID)
	tt := ui.NewTester(a.View, 1600, 1000)
	if err := tt.Click("Message to " + child.Title); err != nil {
		t.Fatal(err)
	}
	tt.Type("Queue the next check")
	tt.Key(0, ui.KeyEnter)
	if len(a.state.Queue) != 1 || a.state.Queue[0].SessionID != child.ID || a.sideComposer(child.ID).Draft != "" {
		t.Fatal("running side session did not queue its own message")
	}
	queuedID := a.state.Queue[0].ID
	if err := tt.Click("Edit queued message"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.queueEditor.open.Peek() || a.queueEditor.draft.Peek() != "Queue the next check" || a.queueEditor.row.ID != queuedID || a.queueEditor.row.SessionID != child.ID {
		t.Fatal("queue editor opened for the wrong message")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Review the next check")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	snapshot := desktopSnapshot(t, a.service, a.sessionID, child.ID)
	if a.queueEditor.open.Peek() || len(snapshot.Queue) != 1 || snapshot.Queue[0].ID != queuedID || snapshot.Queue[0].SessionID != child.ID || snapshot.Queue[0].Text != "Review the next check" {
		t.Fatalf("queued edit did not update the original side message: %+v", snapshot.Queue)
	}
	if a.sideComposer(child.ID).Draft != "" || a.draft != "Preserve central draft" {
		t.Fatal("queue edit crossed composer ownership")
	}
}
