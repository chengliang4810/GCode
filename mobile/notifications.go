package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"gcode/internal/contracts"
)

type runNoticeKind string

const (
	noticeCompleted runNoticeKind = "completed"
	noticeFailed    runNoticeKind = "failed"
	noticeQuestion  runNoticeKind = "question"
)

type runNotice struct {
	sessionID string
	title     string
	kind      runNoticeKind
}

func (n runNotice) label() string {
	switch n.kind {
	case noticeQuestion:
		return "Input required"
	case noticeFailed:
		return "Task failed"
	default:
		return "Task completed"
	}
}

// Notice metadata is visible for all sessions. Only the open session receives
// question bodies, so no extra subscription or polling is needed for alerts.
func changedRunNotices(before, after contracts.Snapshot, event contracts.Event) []runNotice {
	if after.Revision < before.Revision {
		return nil
	}
	if event.Snapshot == nil && event.Kind != "run.finished" && event.Kind != "run.failed" && event.Kind != "input.requested" {
		return nil
	}
	var notices []runNotice
	for _, session := range after.Sessions {
		if !session.TopLevel() || event.SessionID != "" && event.SessionID != session.ID {
			continue
		}
		oldIndex := slices.IndexFunc(before.Sessions, func(old contracts.Session) bool { return old.ID == session.ID })
		var previous contracts.SessionStatus
		if oldIndex >= 0 {
			previous = before.Sessions[oldIndex].Status
		}
		var kind runNoticeKind
		switch {
		case event.Kind == "run.finished" && event.RunID != "":
			kind = settledRunNotice(before.Runs, after.Runs, event.RunID)
		case session.Status == contracts.AwaitingInput && previous != contracts.AwaitingInput:
			kind = noticeQuestion
		case session.Status == contracts.Errored && previous != contracts.Errored && (oldIndex >= 0 || event.Kind == "run.failed"):
			kind = noticeFailed
		case session.Status == contracts.Idle && (previous == contracts.Working || previous == contracts.AwaitingInput) && session.LastOutcome == "completed":
			kind = noticeCompleted
		}
		if kind != "" {
			notices = append(notices, runNotice{sessionID: session.ID, title: session.Title, kind: kind})
		}
	}
	return notices
}

func settledRunNotice(before, after []contracts.Run, id string) runNoticeKind {
	index := slices.IndexFunc(after, func(run contracts.Run) bool { return run.ID == id })
	if index < 0 || after[index].Compacting {
		return ""
	}
	status := after[index].Status
	if slices.ContainsFunc(before, func(run contracts.Run) bool { return run.ID == id && run.Status == status }) {
		return ""
	}
	switch status {
	case contracts.RunStatusCompleted:
		return noticeCompleted
	case contracts.RunStatusFailed:
		return noticeFailed
	default:
		return ""
	}
}

const maxRunNotices = 16

type mobileNotifications struct {
	background  bool
	items       []runNotice
	delivery    chan mygo.NotificationOptions
	cancel      context.CancelFunc
	pendingOpen *notificationTarget
	question    mobileQuestionForm
}

func (n *mobileNotifications) start() {
	ctx, cancel := context.WithCancel(context.Background())
	n.cancel = cancel
	queue := make(chan mygo.NotificationOptions, maxRunNotices)
	n.delivery = queue
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case options := <-queue:
				if ctx.Err() != nil {
					return
				}
				showCtx, done := context.WithTimeout(ctx, 30*time.Second)
				err := mygo.NewNotification(options).ShowContext(showCtx)
				done()
				if err != nil && ctx.Err() == nil {
					slog.Warn("mobile notification delivery failed", "error", err)
				}
			}
		}
	}()
}

func (a *app) bindNotificationLink(l *link) {
	window := a.win
	l.onChanged(func() {
		if window != nil {
			window.Update(func() {
				if a.link != l {
					return
				}
				// The standing connection follows the host: a link that came
				// up, or lost its host, changes what the notification says, and
				// a phone with no live stream has nothing to keep alive.
				a.syncKeepalive()
				if a.notifications.pendingOpen != nil {
					a.openPendingNotification()
				}
			})
		}
	})
	l.mu.Lock()
	l.runNotices = func(items []runNotice) {
		if window != nil {
			window.Update(func() {
				if a.link == l {
					a.receiveRunNotices(items)
				}
			})
		}
	}
	l.mu.Unlock()
}

func (a *app) receiveRunNotices(items []runNotice) {
	n := &a.notifications
	for _, item := range items {
		n.remove(item.sessionID)
		if item.kind == noticeQuestion {
			if len(n.items) >= maxRunNotices {
				n.items = n.items[1:]
			}
			n.items = append(n.items, item)
		}
		if !n.background && a.screen == screenTranscript && a.openSession == item.sessionID &&
			(item.kind == noticeCompleted || item.kind == noticeFailed) {
			continue
		}
		if n.delivery != nil {
			// The notification says what happened as its title and names the
			// app as its subtitle: the system draws the two on separate lines,
			// so the copy needs no separator of its own.
			options := mygo.NotificationOptions{
				ID: notificationID(a.deviceAddress, item), Group: "gcode-sessions",
				Title:    a.t(item.label()),
				Subtitle: "GCode",
				// The conversation title and prompt remain in the app.
				Body: a.t("Open conversation"),
			}
			select {
			case n.delivery <- options:
			default:
				// Keep the delivery queue bounded if posting stalls.
			}
		}
	}
}

func (n *mobileNotifications) remove(sessionID string) {
	n.items = slices.DeleteFunc(n.items, func(item runNotice) bool { return item.sessionID == sessionID })
}

type notificationTarget struct {
	device    string
	sessionID string
	kind      runNoticeKind
	selecting bool
}

func notificationDevice(address string) string {
	hash := sha256.Sum256([]byte(address))
	return hex.EncodeToString(hash[:16])
}

func notificationID(address string, item runNotice) string {
	return "gcode-run:" + notificationDevice(address) + ":" + string(item.kind) + ":" + base64.RawURLEncoding.EncodeToString([]byte(item.sessionID))
}

func parseNotificationID(id string) (notificationTarget, bool) {
	parts := strings.Split(id, ":")
	if len(parts) != 4 || parts[0] != "gcode-run" || len(parts[1]) != 32 || len(parts[3]) > 512 {
		return notificationTarget{}, false
	}
	kind := runNoticeKind(parts[2])
	if kind != noticeQuestion && kind != noticeFailed && kind != noticeCompleted {
		return notificationTarget{}, false
	}
	session, err := base64.RawURLEncoding.DecodeString(parts[3])
	return notificationTarget{device: parts[1], sessionID: string(session), kind: kind}, err == nil && len(session) > 0
}

func (a *app) openPendingNotification() {
	target := a.notifications.pendingOpen
	if target == nil || a.busy {
		return
	}
	if target.device == notificationDevice(a.deviceAddress) {
		if a.link.connected() {
			a.notifications.pendingOpen = nil
			a.openRunNotice(runNotice{sessionID: target.sessionID, kind: target.kind})
		}
		return
	}
	if !target.selecting {
		for _, host := range a.bindings.Hosts {
			if target.device == notificationDevice(host.Host) {
				target.selecting = true
				a.selectDevice(host.Host)
				return
			}
		}
	}
	a.notifications.pendingOpen = nil
}

func (a *app) openRunNotice(notice runNotice) {
	a.notifications.remove(notice.sessionID)
	session, ok := a.link.session(notice.sessionID)
	if !ok {
		a.notice = a.t("This conversation is no longer on the host")
		return
	}
	if session.SideChat {
		return
	}
	a.open(notice.sessionID)
	if notice.kind == noticeQuestion && session.Status == contracts.AwaitingInput {
		a.openNotificationQuestion(notice.sessionID)
	}
}
