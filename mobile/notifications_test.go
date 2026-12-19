package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/remote"
)

func TestMobileNotificationFromUnscopedStream(t *testing.T) {
	l := newLink()
	l.phase = phaseLive
	l.streamVersion = 1
	l.mirror.state = contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{
		{ID: "completed", Status: contracts.Working},
		{ID: "failed", Status: contracts.Working},
		{ID: "question", Status: contracts.Working},
		{ID: "interrupted", Status: contracts.Working},
		{ID: "child", Status: contracts.Working, SubagentType: "delegate"},
	}}
	var got []runNotice
	l.runNotices = func(items []runNotice) { got = append(got, items...) }
	frames := make(chan contracts.Event, 6)
	makeFrame := func(id, kind string, status contracts.SessionStatus, runStatus string) contracts.Event {
		snapshot := contracts.Snapshot{
			Revision: 2,
			Sessions: []contracts.Session{{ID: id, Title: id, ProjectID: "store", Status: status}},
			Projects: []contracts.Project{{ID: "store", Name: "Store"}},
		}
		if id == "child" {
			snapshot.Sessions[0].SubagentType = "delegate"
		}
		if runStatus != "" {
			snapshot.Runs = []contracts.Run{{ID: id, SessionID: id, Status: runStatus}}
		}
		return contracts.Event{Kind: contracts.EventKind(kind), SessionID: id, RunID: id, Snapshot: &snapshot}
	}
	finished := makeFrame("completed", "run.finished", contracts.Idle, contracts.RunStatusCompleted)
	frames <- finished
	frames <- finished
	frames <- makeFrame("failed", "run.finished", contracts.Errored, contracts.RunStatusFailed)
	frames <- makeFrame("question", "input.requested", contracts.AwaitingInput, "")
	frames <- makeFrame("interrupted", "run.finished", contracts.Idle, contracts.RunStatusInterrupted)
	frames <- makeFrame("child", "run.finished", contracts.Idle, contracts.RunStatusCompleted)
	close(frames)
	l.read(context.Background(), frames, 1)
	want := []runNotice{
		{sessionID: "completed", title: "completed", project: "Store", kind: noticeCompleted},
		{sessionID: "failed", title: "failed", project: "Store", kind: noticeFailed},
		{sessionID: "question", title: "question", project: "Store", kind: noticeQuestion},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("notices = %+v, want %+v", got, want)
	}
}

func TestMobileNotificationSystemRoute(t *testing.T) {
	a := newApp()
	a.deviceAddress = "https://example.invalid"
	a.notifications.delivery = make(chan mygo.NotificationOptions, 1)
	for _, kind := range []runNoticeKind{noticeCompleted, noticeFailed, noticeQuestion} {
		t.Run(string(kind), func(t *testing.T) {
			item := runNotice{sessionID: "test-session", title: "Fix checkout", project: "Store", kind: kind}
			a.receiveRunNotices([]runNotice{item})
			if hasCard := len(a.notifications.items) != 0; hasCard != (kind == noticeQuestion) {
				t.Fatal("only a pending question should have an in-app card")
			}
			select {
			case native := <-a.notifications.delivery:
				target, ok := parseNotificationID(native.ID)
				if !ok || target.sessionID != item.sessionID || target.kind != kind || target.device != notificationDevice(a.deviceAddress) {
					t.Fatalf("invalid notification route: %+v", target)
				}
				if native.Body != a.t("%s (Project: %s)", "Fix checkout", "Store") || native.Title != a.t(item.label()) || native.Subtitle != "GCode" {
					t.Fatal("system notification should identify the conversation and project")
				}
			default:
				t.Fatal("notice did not reach the native delivery queue")
			}
		})
	}
}

func TestMobileNotificationSkipsVisibleConversationOutcome(t *testing.T) {
	a := newApp()
	a.screen, a.openSession = screenTranscript, "current"
	a.notifications.delivery = make(chan mygo.NotificationOptions, 2)
	for _, kind := range []runNoticeKind{noticeCompleted, noticeFailed, noticeQuestion} {
		a.receiveRunNotices([]runNotice{{sessionID: "current", kind: kind}})
	}
	a.receiveRunNotices([]runNotice{{sessionID: "other", kind: noticeFailed}})
	for _, want := range []runNotice{{sessionID: "current", kind: noticeQuestion}, {sessionID: "other", kind: noticeFailed}} {
		select {
		case got := <-a.notifications.delivery:
			if got.ID != notificationID(a.deviceAddress, want) {
				t.Fatalf("notification = %q, want %v", got.ID, want)
			}
		default:
			t.Fatalf("missing notification for %v", want)
		}
	}
	a.notifications.background = true
	a.receiveRunNotices([]runNotice{{sessionID: "current", kind: noticeCompleted}})
	select {
	case got := <-a.notifications.delivery:
		if got.ID != notificationID(a.deviceAddress, runNotice{sessionID: "current", kind: noticeCompleted}) {
			t.Fatalf("unexpected background notification: %q", got.ID)
		}
	default:
		t.Fatal("missing background notification for the open conversation")
	}
}

func TestMobileNotificationQuestionSendsStructuredAnswer(t *testing.T) {
	request := &contracts.Question{ID: "request-1", Pages: []contracts.QuestionPage{
		{Question: "Pick a mode", Options: []contracts.QuestionOption{{Label: "Fast"}, {Label: "Thorough"}}},
		{Question: "Pick features", MultiSelect: true, Options: []contracts.QuestionOption{{Label: "A"}, {Label: "B"}}},
		{Question: "Other instructions"},
	}}
	received := make(chan contracts.AnswerQuestion, 1)
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/commands" {
			http.NotFound(w, r)
			return
		}
		var submission struct {
			CommandID string
			Command   struct {
				Kind string
				contracts.AnswerQuestion
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&submission); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if submission.Command.Kind != "request.answer" {
			t.Errorf("unexpected request: %s", submission.Command.Kind)
		}
		received <- submission.Command.AnswerQuestion
		writeCommandAccepted(w, submission.CommandID)
	}))
	t.Cleanup(host.Close)
	client, err := remote.NewClient(host.URL, "fake-test-device-placeholder")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	a := newApp()
	a.openSession, a.screen = "s1", screenTranscript
	a.link.client, a.link.phase, a.link.historyReceived = client, phaseLive, "s1"
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: a.openSession, Status: contracts.AwaitingInput}},
		Messages: map[string][]contracts.Message{a.openSession: {{Blocks: []contracts.Block{{Question: request}}}}},
	}
	if q, loading := a.link.pendingQuestion(a.openSession); q != request || loading {
		t.Fatalf("question = %+v, loading = %t", q, loading)
	}
	a.openNotificationQuestion(a.openSession)
	form := &a.notifications.question
	form.use(request)
	a.advanceNotificationQuestion(form, request)
	if form.failure == "" || form.page != 0 {
		t.Fatal("blank answer advanced to the next page")
	}
	form.picks[0][1] = true
	a.advanceNotificationQuestion(form, request)
	form.picks[1][0], form.picks[1][1] = true, true
	a.advanceNotificationQuestion(form, request)
	form.text[2] = "  Keep the names.  "
	a.advanceNotificationQuestion(form, request)
	if !form.accepted || sheetOpen(form.open) || form.failure != "" {
		t.Fatalf("answer form did not accept the request: %+v", form)
	}
	select {
	case command := <-received:
		want := []contracts.QuestionAnswer{{Options: []string{"Thorough"}}, {Options: []string{"A", "B"}}, {Text: "Keep the names."}}
		if command.SessionID != a.openSession || command.ID != request.ID || !reflect.DeepEqual(command.QuestionAnswers, want) {
			t.Fatalf("host received %+v, want answers %+v", command, want)
		}
	case <-time.After(time.Second):
		t.Fatal("host did not receive the answer")
	}
}

func TestMobileNotificationQuestionSheetNarrowDark(t *testing.T) {
	a := newApp()
	a.screen, a.openSession = screenTranscript, "question-conversation"
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: a.openSession, Status: contracts.AwaitingInput}},
		Messages: map[string][]contracts.Message{a.openSession: {{Blocks: []contracts.Block{{Question: &contracts.Question{
			ID: "q1", Pages: []contracts.QuestionPage{{Question: "What should I do?", Options: []contracts.QuestionOption{{Label: "Continue"}}}},
		}}}}}},
	}
	a.receiveRunNotices([]runNotice{{sessionID: a.openSession, kind: noticeQuestion}})
	tt := ui.NewTesterWith(a.view, 320, 400, ui.TesterOptions{Dark: true})
	tt.Frame()
	if err := tt.Click(a.t("Input required")); err != nil {
		t.Fatalf("open question from the notification: %v", err)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleRadio, "Continue"); !ok {
		t.Fatalf("question choice missing at 320 DIP: %v", tt.Texts())
	}
	if submit, ok := tt.AccessByRole(ui.RoleButton, a.t("Submit")); !ok || !submit.Disabled {
		t.Fatalf("offline question submit = %+v, found %t", submit, ok)
	}
}
