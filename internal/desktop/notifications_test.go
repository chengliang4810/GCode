package desktop

import (
	"context"
	"errors"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func activeNotificationRun(t *testing.T) contracts.Snapshot {
	t.Helper()
	app := turnCatalogApp(t)
	settings := app.state.Settings
	settings.Notifications = contracts.NotificationSettings{Enabled: true, Sound: true, Completion: true, Questions: true, Errors: true}
	desktopExecute(t, app.service, contracts.UpdateSettings{Settings: &settings})
	desktopExecute(t, app.service, contracts.SendMessage{SessionID: app.sessionID, Text: "Review changes"})
	active := awaitDesktopSnapshot(t, app.service, app.sessionID, func(s contracts.Snapshot) bool {
		return len(s.Runs) > 0 && s.Runs[0].SessionID == app.sessionID && s.Runs[0].Status == "running"
	})
	if active.Sessions[0].ID != app.sessionID {
		t.Fatal("active conversation is missing from notification snapshot")
	}
	return active
}

func notificationTestController(snapshot contracts.Snapshot) *desktopNotifications {
	n := newDesktopNotifications(snapshot)
	n.queue = make(chan desktopNotice, 64)
	return n
}

func TestDesktopNotificationsCompletionEdgesAndInitialBaseline(t *testing.T) {
	snapshot := activeNotificationRun(t)
	snapshot.Runs[0].Status = "completed"
	snapshot.Sessions[0].Status = contracts.Idle
	snapshot.Sessions[0].LastOutcome = "completed"
	n := notificationTestController(snapshot)
	n.Observe(snapshot, false)
	if len(n.queue) != 0 {
		t.Fatal("startup replayed a completed historical run")
	}
	snapshot.Runs = append(snapshot.Runs, contracts.Run{ID: "new-run", SessionID: snapshot.Sessions[0].ID, Status: "completed"})
	n.Observe(snapshot, false)
	n.Observe(snapshot, false)
	if len(n.queue) != 1 {
		t.Fatalf("new completed run produced %d notices", len(n.queue))
	}
	got := <-n.queue
	if got.Kind != notificationCompleted || got.SessionID != snapshot.Sessions[0].ID || got.Body != snapshot.Sessions[0].Title || !got.Desktop || !got.Sound {
		t.Fatalf("completion notice: %+v", got)
	}
}

func TestDesktopNotificationActivation(t *testing.T) {
	for _, test := range []struct {
		name, target string
		closed       bool
		wantSession  string
		wantRoute    string
	}{
		{"open source conversation", "source", false, "source", "chat"},
		{"deleted source keeps current conversation", "deleted", false, "current", "settings"},
		{"connection alert keeps current conversation", "", false, "current", "settings"},
		{"closed window ignores click", "source", true, "current", "settings"},
	} {
		t.Run(test.name, func(t *testing.T) {
			app := testApp(t)
			if len(app.state.Sessions) < 2 {
				t.Fatal("fixture needs two conversations")
			}
			current, source := app.state.Sessions[0], app.state.Sessions[1]
			target, wantSession := test.target, current.ID
			if target == "source" {
				target = source.ID
			}
			if test.wantSession == "source" {
				wantSession = source.ID
			}
			app.selectSession(current.ID)
			app.navigate("settings")
			app.rightExpanded = true
			app.focusComposer = false
			app.closed = test.closed
			app.activateDesktopNotification(target)
			app.closed = false // Allow cleanup to close the private core.
			if app.sessionID != wantSession || app.route != test.wantRoute {
				t.Fatalf("notification opened session %q route %q", app.sessionID, app.route)
			}
			if test.wantRoute == "chat" {
				if app.projectID != source.ProjectID || !app.focusComposer || app.rightExpanded {
					t.Fatalf("source project/input not focused: project=%q focus=%t", app.projectID, app.focusComposer)
				}
			} else if app.focusComposer {
				t.Fatal("notification without an available target moved input focus")
			}
		})
	}
}

func TestDesktopNotificationConnectionHasNoSessionTarget(t *testing.T) {
	active := activeNotificationRun(t)
	n := notificationTestController(active)
	n.ObserveEvent(contracts.Event{Kind: "connection.disconnected"}, active.Settings, false)
	if len(n.queue) != 1 {
		t.Fatalf("expected one connection notice, got %d", len(n.queue))
	}
	if notice := <-n.queue; notice.SessionID != "" {
		t.Fatalf("connection notice targets conversation %q", notice.SessionID)
	}
}

func TestDesktopNotificationsIndependentSettings(t *testing.T) {
	active := activeNotificationRun(t)
	for _, test := range []struct {
		name                         string
		prefs                        contracts.NotificationSettings
		focused, desktop, sound, any bool
	}{
		{"disabled", contracts.NotificationSettings{}, false, false, false, false},
		{"background banner", contracts.NotificationSettings{Enabled: true}, false, true, false, true},
		{"foreground suppressed", contracts.NotificationSettings{Enabled: true}, true, false, false, false},
		{"foreground allowed", contracts.NotificationSettings{Enabled: true, WhenFocused: true}, true, true, false, true},
		{"sound without desktop", contracts.NotificationSettings{Sound: true, Completion: true}, true, false, true, true},
		{"completion category off", contracts.NotificationSettings{Sound: true, Questions: true, Errors: true}, false, false, false, false},
		{"master sound off", contracts.NotificationSettings{Completion: true}, false, false, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			snapshot := contracts.CloneSnapshot(active)
			snapshot.Settings.Notifications = test.prefs
			n := notificationTestController(snapshot)
			snapshot.Runs[0].Status = "completed"
			snapshot.Sessions[0].Status = contracts.Idle
			n.Observe(snapshot, test.focused)
			if (len(n.queue) == 1) != test.any {
				t.Fatalf("notice count: %d", len(n.queue))
			}
			if test.any {
				got := <-n.queue
				if got.Desktop != test.desktop || got.Sound != test.sound {
					t.Fatalf("notice routing: %+v", got)
				}
			}
		})
	}
}

func TestDesktopNotificationsQuestionsErrorsAndInterruptions(t *testing.T) {
	snapshot := activeNotificationRun(t)
	n := notificationTestController(snapshot)
	snapshot.Sessions[0].Status = contracts.AwaitingInput
	snapshot.Messages = map[string][]contracts.Message{snapshot.Sessions[0].ID: {{Blocks: []contracts.Block{
		{Question: &contracts.Question{ID: "question-1", Pages: []contracts.QuestionPage{{Question: "Choose", Header: "Choose"}}}},
	}}}}
	n.Observe(snapshot, false)
	n.Observe(snapshot, false)
	snapshot.Messages[snapshot.Sessions[0].ID][0].Blocks[0].Question.ID = "question-2"
	n.Observe(snapshot, false)
	if len(n.queue) != 2 {
		t.Fatalf("distinct unanswered questions: %d", len(n.queue))
	}
	for range 2 {
		if got := <-n.queue; got.Kind != notificationQuestion || !got.Sound {
			t.Fatalf("question routing: %+v", got)
		}
	}
	snapshot.Sessions[0].Status = contracts.Errored
	snapshot.Runs[0].Status = "failed"
	n.Observe(snapshot, false)
	n.Observe(snapshot, false)
	if len(n.queue) != 1 || (<-n.queue).Kind != notificationError {
		t.Fatal("run failure and session error were not deduplicated")
	}
	snapshot.Sessions[0].Status = contracts.Working
	snapshot.Runs[0].Status = "running"
	n.Observe(snapshot, false)
	snapshot.Sessions[0].Status = contracts.Idle
	snapshot.Sessions[0].LastOutcome = "interrupted"
	snapshot.Runs[0].Status = "interrupted"
	n.Observe(snapshot, false)
	if len(n.queue) != 0 {
		t.Fatal("intentional interruption produced a completion/error alert")
	}
}

func TestDesktopNotificationsAvoidSubagentFloodAndReconnectDuplicates(t *testing.T) {
	snapshot := activeNotificationRun(t)
	snapshot.Sessions[0].ParentSessionID = "parent"
	snapshot.Sessions[0].SubagentType = "explorer"
	n := notificationTestController(snapshot)
	snapshot.Runs[0].Status = "completed"
	n.Observe(snapshot, false)
	if len(n.queue) != 0 {
		t.Fatal("child run produced its own completion notification")
	}
	for range 2 {
		n.ObserveEvent(contracts.Event{Kind: "connection.disconnected"}, snapshot.Settings, false)
	}
	n.ObserveEvent(contracts.Event{Kind: "connection.connected"}, snapshot.Settings, false)
	n.ObserveEvent(contracts.Event{Kind: "connection.disconnected"}, snapshot.Settings, false)
	if len(n.queue) != 2 {
		t.Fatalf("disconnect episodes produced %d notices", len(n.queue))
	}
}

func TestDesktopNotificationsUserSideChatsAndForks(t *testing.T) {
	active := activeNotificationRun(t)
	for _, conversation := range []struct {
		name string
		side bool
	}{{name: "side chat", side: true}, {name: "fork"}} {
		t.Run(conversation.name, func(t *testing.T) {
			for _, event := range []struct {
				name string
				kind notificationKind
			}{
				{"completion", notificationCompleted},
				{"question", notificationQuestion},
				{"failure", notificationError},
			} {
				t.Run(event.name, func(t *testing.T) {
					snapshot := contracts.CloneSnapshot(active)
					snapshot.Sessions[0].ParentSessionID = "user-parent"
					snapshot.Sessions[0].SideChat = conversation.side
					n := notificationTestController(snapshot)
					switch event.kind {
					case notificationCompleted:
						snapshot.Sessions[0].Status = contracts.Idle
						snapshot.Runs[0].Status = "completed"
					case notificationQuestion:
						snapshot.Sessions[0].Status = contracts.AwaitingInput
					case notificationError:
						snapshot.Sessions[0].Status = contracts.Errored
						snapshot.Runs[0].Status = "failed"
					}
					n.Observe(snapshot, false)
					n.Observe(snapshot, false)
					if len(n.queue) != 1 {
						t.Fatalf("user conversation produced %d notices", len(n.queue))
					}
					if got := <-n.queue; got.Kind != event.kind {
						t.Fatalf("notice kind = %s, want %s", got.Kind, event.kind)
					}
				})
			}
		})
	}
}

func TestDesktopNotificationsCloseCancelsDelivery(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	sink := nativeNotificationSink{}
	n := newDesktopNotifications(contracts.Snapshot{})
	n.Start(ctx, sink)
	t.Cleanup(n.Close)
	n.queue <- desktopNotice{Kind: notificationCompleted}
	n.Close()
	select {
	case <-n.done:
	case <-time.After(time.Second):
		t.Fatal("notification worker leaked after window closure")
	}
	cancel()
	if err := sink.Deliver(ctx, desktopNotice{Desktop: true, Sound: true}); !errors.Is(err, context.Canceled) {
		t.Fatalf("closed notification delivery returned %v", err)
	}
}

func TestDesktopNotificationsAppliedBusinessSnapshotReachesDelivery(t *testing.T) {
	app := testApp(t)
	settings := app.state.Settings
	settings.Notifications = contracts.NotificationSettings{Enabled: true, Sound: true, Completion: true}
	desktopExecute(t, app.service, contracts.UpdateSettings{Settings: &settings})
	app.apply(desktopSnapshot(t, app.service))
	session := app.state.Sessions[0]
	app.selectSession(session.ID)
	app.notifications = notificationTestController(app.state)
	finished := sendDesktopMessage(t, app, session.ID, "Review changes")
	app.apply(finished)
	if len(app.notifications.queue) != 1 {
		t.Fatalf("completion queued %d notices", len(app.notifications.queue))
	}
	notice := <-app.notifications.queue
	if notice.Kind != notificationCompleted || notice.SessionID != session.ID || notice.Body != session.Title || !notice.Sound || !notice.Desktop {
		t.Fatalf("business snapshot delivery: %+v", notice)
	}
}

func TestSessionSelectionOwnsReadAcknowledgement(t *testing.T) {
	a := testApp(t)
	first, second := a.state.Sessions[0].ID, a.state.Sessions[1].ID
	a.selectSession(first)
	holdDesktopJobs(t, a)
	verify := func(id string, unread bool, action func(), want int) {
		t.Helper()
		if err := a.service.UpdateSession(t.Context(), contracts.UpdateSession{ID: id, Unread: &unread}); err != nil {
			t.Fatal(err)
		}
		a.apply(desktopSnapshot(t, a.service, a.sessionScopeIDs()...))
		action()
		count := 0
		for len(a.jobs) > 0 {
			job := <-a.jobs
			if cmd, ok := job.Operation.(contracts.UpdateSession); ok && cmd.ID == id && cmd.Unread != nil && !*cmd.Unread {
				count++
			}
		}
		if count != want {
			t.Fatalf("selection %s queued %d read updates, want %d", id, count, want)
		}
	}
	verify(second, true, func() { a.selectSession(second) }, 1)
	verify(second, true, func() { a.selectSession(second) }, 1)
	verify(first, false, func() { a.selectSession(first) }, 0)
	verify(first, true, func() { a.markSessionRead(first) }, 1)
}
