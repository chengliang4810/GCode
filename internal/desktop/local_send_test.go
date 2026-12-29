package desktop

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func holdDesktopJobs(t *testing.T, a *App) {
	t.Helper()
	a.jobs = make(chan appJob, 128)
	t.Cleanup(func() { a.jobs = nil })
}

func TestSteeringMessageShowsContentWithoutStatusOrCancel(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			a.palette = design.Palette("gcode-"+mode, mode == "dark")
			m := steeringMessage(contracts.QueuedMessage{ID: "correction", Text: "Use the smaller file"})
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				a.userMessage(m)
			}, 360, 240)
			tt.Frame()
			if !tt.HasText("Use the smaller file") || tt.HasText("Steering the running response") {
				t.Fatal("user message must show the correction text without the status")
			}
			if _, ok := tt.Find("Cancel this correction"); ok {
				t.Fatal("the sent correction still offers a cancel button")
			}
		})
	}
}

func nextSendJob(t *testing.T, a *App) contracts.SendMessage {
	t.Helper()
	select {
	case job := <-a.jobs:
		a.jobs = nil
		if _, ok := job.Operation.(contracts.SendMessage); !ok {
			t.Fatalf("expected send, got %T", job.Operation)
		}
		return job.Operation.(contracts.SendMessage)
	default:
		t.Fatal("send was not dispatched")
		return contracts.SendMessage{}
	}
}

func requestMessages(a *App, sessionID, requestID string) []contracts.Message {
	return slices.DeleteFunc(slices.Clone(a.projectedMessages(sessionID)), func(m contracts.Message) bool {
		return m.RequestID != requestID
	})
}

func TestLocalSendShowsBubbleBeforeCoreAccepts(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, width := range []int{900, 1320} {
			for _, mode := range []string{"new", "existing"} {
				t.Run(fmt.Sprintf("%s/%d/%s", theme, width, mode), func(t *testing.T) {
					a := testApp(t)
					session := ""
					if mode == "existing" {
						session = a.state.Sessions[0].ID
						a.selectSession(session)
					}
					a.state.Settings.Appearance.Mode = theme
					a.draft = "Immediately visible user message"
					a.attachments = []contracts.Attachment{{ID: "file", Name: "notes.txt", MIME: "text/plain"}}
					before := len(a.state.Messages[session])
					holdDesktopJobs(t, a)
					if !a.send(a.draft, "") {
						t.Fatal("send refused")
					}
					command := nextSendJob(t, a)
					if a.draft != "" || len(a.attachments) != 0 || len(a.state.Messages[session]) != before {
						t.Fatal("send did not clear composer, or changed core state")
					}
					tt := ui.NewTester(a.View, float32(width), 880)
					// No elapsed time or service execution: the very first
					// post-send build must contain the bubble and attachment.
					if !tt.HasText(command.Text) || !tt.HasText("notes.txt") {
						t.Fatal("first frame omitted the pending bubble or attachment")
					}
					if _, ok := tt.Find("send-status:" + command.RequestID); ok {
						t.Fatal("pending bubble showed a sending status row")
					}
					bubbles := requestMessages(a, session, command.RequestID)
					if len(bubbles) != 1 || len(bubbles[0].Blocks) != 2 {
						t.Fatalf("pending message = %+v", bubbles)
					}
					snapshot := contracts.CloneSnapshot(a.state)
					snapshot.Revision++
					a.apply(snapshot)
					if len(requestMessages(a, session, command.RequestID)) != 1 {
						t.Fatal("unrelated snapshot erased the local bubble")
					}
				})
			}
		}
	}
}

func TestLocalSendConfirmationDoesNotDuplicate(t *testing.T) {
	for _, newSession := range []bool{false, true} {
		for _, ackFirst := range []bool{false, true} {
			t.Run(fmt.Sprintf("new=%t/ackFirst=%t", newSession, ackFirst), func(t *testing.T) {
				a := testApp(t)
				if !newSession {
					a.selectSession(a.state.Sessions[0].ID)
				}
				holdDesktopJobs(t, a)
				a.draft = "Repeated text"
				if !a.send(a.draft, "") {
					t.Fatal("send refused")
				}
				command := nextSendJob(t, a)
				req := command
				snapshot := contracts.CloneSnapshot(a.state)
				snapshot.Revision++
				sessionID := req.SessionID
				if newSession {
					sessionID = "created"
					snapshot.Sessions = append(snapshot.Sessions, contracts.Session{ID: sessionID})
				}
				snapshot.Runs = append(snapshot.Runs, contracts.Run{ID: "accepted", RequestID: req.RequestID, SessionID: sessionID})
				message := contracts.Message{ID: "accepted-user", RequestID: req.RequestID, SessionID: sessionID, Role: "user",
					Blocks: []contracts.Block{{ID: "accepted-text", Kind: "text", Text: req.Text}}}
				snapshot.Messages[sessionID] = append(snapshot.Messages[sessionID], message)
				if ackFirst {
					a.commandFinished(command, nil)
					if len(requestMessages(a, req.SessionID, req.RequestID)) != 1 {
						t.Fatal("acknowledgment erased bubble before the snapshot")
					}
				}
				a.applyEvent(contracts.Event{Kind: "run.started", RequestID: req.RequestID, SessionID: sessionID, RunID: "accepted", Snapshot: &snapshot})
				if !ackFirst {
					a.commandFinished(command, nil)
				}
				if len(requestMessages(a, sessionID, req.RequestID)) != 1 || a.localSendByRequest(req.RequestID) != nil {
					t.Fatal("confirmation duplicated or retained the local bubble")
				}
			})
		}
	}
}

func TestLocalSendFailureRetainsContentAndRetryPreservesNewDraft(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	holdDesktopJobs(t, a)
	a.draft = "Original failed message"
	a.attachments = []contracts.Attachment{{ID: "original", Name: "original.txt", MIME: "text/plain"}}
	a.send(a.draft, "")
	command := nextSendJob(t, a)
	a.draft = "New draft after sending"
	a.attachments = []contracts.Attachment{{ID: "new", Name: "new.txt", MIME: "text/plain"}}
	a.commandFinished(command, errors.New("delivery failed"))
	tt := ui.NewTester(a.View, 1320, 880)
	if !tt.HasText(command.Text) || !tt.HasText("Send failed") {
		t.Fatal("failure discarded the message or its status")
	}
	if _, ok := tt.Find("Retry"); !ok || a.errorText != "" {
		t.Fatal("failure row has no retry action, or is covered by a dialog")
	}
	holdDesktopJobs(t, a)
	a.retryLocalSend(command.RequestID)
	retry := nextSendJob(t, a)
	if retry.RequestID != command.RequestID || retry.Text != command.Text ||
		!slices.Equal(retry.Attachments, command.Attachments) {
		t.Fatal("retry did not preserve the original request")
	}
	if a.draft != "New draft after sending" || len(a.attachments) != 1 || a.attachments[0].ID != "new" {
		t.Fatal("retry overwrote the newer draft or attachment")
	}
}

func TestLocalSendQueueAndIdenticalTextUseRequestIdentity(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	holdDesktopJobs(t, a)
	a.send("Identical", "")
	first := nextSendJob(t, a)
	holdDesktopJobs(t, a)
	a.send("Identical", "")
	second := nextSendJob(t, a)
	snapshot := contracts.CloneSnapshot(a.state)
	snapshot.Revision++
	snapshot.Queue = append(snapshot.Queue, contracts.QueuedMessage{
		ID: "queue-accepted", RequestID: first.RequestID, SessionID: a.sessionID, Text: "Identical",
	})
	a.apply(snapshot)
	if len(requestMessages(a, a.sessionID, first.RequestID)) != 0 ||
		len(requestMessages(a, a.sessionID, second.RequestID)) != 1 {
		t.Fatal("queue acknowledgment matched the wrong identical message")
	}
	a.commandFinished(first, nil)
	a.commandFinished(second, errors.New("second failed"))
	if send := a.localSendByRequest(second.RequestID); send == nil || send.failure == "" {
		t.Fatal("older acknowledgment discarded a later send")
	}
}

func TestLocalSendCreationKeepsBubbleUntilHistoryLoads(t *testing.T) {
	a := testApp(t)
	holdDesktopJobs(t, a)
	a.send("New conversation message", "")
	command := nextSendJob(t, a)
	a.commandFinished(command, nil)
	snapshot := contracts.CloneSnapshot(a.state)
	snapshot.Revision++
	snapshot.Sessions = append(snapshot.Sessions, contracts.Session{ID: "created"})
	snapshot.Runs = append(snapshot.Runs, contracts.Run{ID: "new-run", RequestID: command.RequestID, SessionID: "created"})
	a.apply(snapshot)
	if len(requestMessages(a, "created", command.RequestID)) != 1 {
		t.Fatal("new-session metadata removed the bubble before scoped history")
	}
	a.sessionID = "" // Starting another canvas must abandon the old projection.
	a.newConversation()
	a.commandFinished(command, errors.New("late error"))
	a.reconcileLocalSends()
	if len(a.localSends) != 0 || a.draft != "" {
		t.Fatal("late failure crossed canvas generations")
	}
}

func TestLocalSendSideBubbleAndFailurePreserveNewerInput(t *testing.T) {
	a, tt, child := sideViewTester(t)
	holdDesktopJobs(t, a)
	state := a.sideComposer(child.ID)
	state.Draft = "Immediate side message"
	if !a.sendSideMessage(child, state, state.Draft, "") {
		t.Fatal("side send refused")
	}
	command := nextSendJob(t, a)
	tt.Frame()
	if state.Draft != "" || !tt.HasText(command.Text) || len(requestMessages(a, child.ID, command.RequestID)) != 1 {
		t.Fatal("side composer did not immediately hand content to the bubble")
	}
	state.Draft = "Newer side message"
	state.Attachments = []contracts.Attachment{{ID: "later"}}
	a.commandFinished(command, errors.New("side delivery failed"))
	tt.Frame()
	if state.Draft != "Newer side message" || len(state.Attachments) != 1 || !tt.HasText("Send failed") {
		t.Fatal("side failure lost a later edit or the failed bubble")
	}
}

func TestLocalSendSideSuccessKeepsIdenticalNewDraft(t *testing.T) {
	a := testApp(t)
	child := createSideSession(t, a)
	state := a.sideComposer(child.ID)
	holdDesktopJobs(t, a)
	state.Draft = "Same text typed again"
	state.Attachments = []contracts.Attachment{{ID: "same-file", Name: "same.txt"}}
	a.sendSideMessage(child, state, state.Draft, "")
	command := nextSendJob(t, a)
	state.Draft = command.Text
	state.Attachments = slices.Clone(command.Attachments)
	a.commandFinished(command, nil)
	if state.Draft != command.Text || !slices.Equal(state.Attachments, command.Attachments) {
		t.Fatal("completion erased an identical draft entered after sending")
	}
}

func TestLocalSendDeletedSessionRejectsLateFailure(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.draft = "Independent canvas"
	a.selectSession(firstID)
	holdDesktopJobs(t, a)
	a.send("Message in a deleted conversation", "")
	command := nextSendJob(t, a)
	snapshot := contracts.CloneSnapshot(a.state)
	snapshot.Revision++
	snapshot.Sessions = slices.DeleteFunc(snapshot.Sessions, func(s contracts.Session) bool { return s.ID == firstID })
	delete(snapshot.Messages, firstID)
	a.apply(snapshot)
	a.commandFinished(command, errors.New("late failure"))
	if len(a.localSends) != 0 || a.draft != "Independent canvas" || a.errorText != "" {
		t.Fatal("deleted conversation's failure changed the new canvas")
	}
}

func TestLocalSendAckWithoutSnapshotKeepsBubble(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	holdDesktopJobs(t, a)
	a.send("Accepted, but the snapshot request failed", "")
	command := nextSendJob(t, a)
	a.commandFinished(command, nil)
	// No creationCommandApplied call: the worker could not fetch the command
	// snapshot. A later unrelated event must not erase the pending projection.
	snapshot := contracts.CloneSnapshot(a.state)
	snapshot.Revision++
	a.apply(snapshot)
	if len(requestMessages(a, a.sessionID, command.RequestID)) != 1 {
		t.Fatal("successful acknowledgment without history erased the bubble")
	}
	// Commands may validly update state without adding a user message. Their
	// applied command snapshot still settles that temporary projection.
	a.creationCommandApplied(command, nil)
	if a.localSendByRequest(command.RequestID) != nil {
		t.Fatal("applied command snapshot did not settle a message-less command")
	}
}

func TestPendingMessageProjectionReusesSourceWithoutMutatingHistory(t *testing.T) {
	a := &App{}
	source := []contracts.Message{{ID: "history", Role: "user"}}
	a.state.Messages = map[string][]contracts.Message{"s": source}
	a.state.Queue = []contracts.QueuedMessage{{ID: "q", SessionID: "s", Delivery: "steer", Text: "first"}}
	first := a.projectedMessages("s")
	second := a.projectedMessages("s")
	if &first[0] != &second[0] || len(source) != 1 {
		t.Fatal("stable overlay copied history or mutated it")
	}
	a.state.Queue[0].Text = "changed"
	third := a.projectedMessages("s")
	if &third[0] == &second[0] || third[1].Blocks[0].Text != "changed" {
		t.Fatal("changed overlay stayed cached")
	}
	a.state.Queue = nil
	if got := a.projectedMessages("s"); len(got) != 1 || &got[0] != &source[0] {
		t.Fatal("settled overlay retained stale pending row")
	}
}

func TestLocalSendArrivalOnlyOnce(t *testing.T) {
	a := testApp(t)
	for _, tc := range []struct {
		name, prefix, failure, motion string
		age                           time.Duration
		animate                       bool
	}{
		{"main", "", "", "off", 0, true},
		{"side", "side:conversation:", "", "off", 0, true},
		{"reduced", "", "", "on", 0, false},
		{"failure", "", "unavailable", "off", 0, false},
		{"history", "", "", "off", time.Hour, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a.state.Settings.Appearance.MotionPreference = tc.motion
			a.stageLocalSend(contracts.SendMessage{RequestID: tc.name, Text: "A local draft"}, "A local draft")
			send := a.localSendByRequest(tc.name)
			send.failure = tc.failure
			send.message.CreatedAt = time.Now().Add(-tc.age)
			tt := ui.NewTester(func() {
				a.configureMotion()
				msg := send.message
				msg.ID = "accepted-" + send.message.ID
				if a.beginMessageArrival(msg) || send.presented {
					t.Fatal("a committed row claimed the pending draft's animation")
				}
				msg.ID = tc.prefix + send.message.ID
				if got := a.beginMessageArrival(msg); got != tc.animate || !send.presented {
					t.Fatalf("first mount animated=%v presented=%v", got, send.presented)
				}
				a.state.Settings.Appearance.MotionPreference = "off"
				send.failure = ""
				if a.beginMessageArrival(msg) {
					t.Fatal("remount replayed the entry")
				}
			}, 320, 200)
			t.Cleanup(tt.Close)
		})
	}
}

func TestSendFailureKeepsLiteralAnnotationSuffix(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	holdDesktopJobs(t, a)
	note := contracts.Annotation{Index: 1, Title: "Example", URL: "https://example.com", Element: "button", Text: "Save"}
	a.annotations = []contracts.Annotation{note}
	text := "Literal link\n\n" + note.Link()
	a.draft = text
	a.send(text, "")
	cmd := nextSendJob(t, a)
	if cmd.Text != text || len(cmd.Annotations) != 1 {
		t.Fatal("expected separate body and annotation")
	}
	a.commandFinished(cmd, errors.New("delivery failed"))
	if a.draft != text {
		t.Fatalf("lost user text: %q", a.draft)
	}
	a.draft = "Literal link"
	holdDesktopJobs(t, a)
	a.retryLocalSend(cmd.RequestID)
	retry := nextSendJob(t, a)
	if retry.Text != text || a.draft != "Literal link" || len(a.annotations) != 1 {
		t.Fatal("retry cleared a different draft")
	}
}

func TestLocalSendExpiredSteeringKeepsDraftAndDoesNotRetarget(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	setSessionStatus(a, contracts.Working)
	holdDesktopJobs(t, a)
	a.draft = "Only for the first run"
	a.attachments = []contracts.Attachment{{ID: "retained", Name: "notes.txt"}}
	a.send(a.draft, contracts.DeliverySteer)
	cmd := nextSendJob(t, a)
	a.state.Runs[len(a.state.Runs)-1].Status = contracts.RunStatusCompleted
	a.state.Runs = append(a.state.Runs, contracts.Run{SessionID: a.sessionID, ID: "second", Status: contracts.RunStatusRunning})
	a.commandFinished(cmd, contracts.ErrRunChanged)
	if cmd.RunID != "active" || a.draft != cmd.Text || !slices.Equal(a.attachments, cmd.Attachments) {
		t.Fatal("a delayed refusal lost the original draft or target")
	}
	holdDesktopJobs(t, a)
	a.retryLocalSend(cmd.RequestID)
	if len(queuedOperations[contracts.SendMessage](a)) != 0 {
		t.Fatal("expired steering was retried")
	}
}
