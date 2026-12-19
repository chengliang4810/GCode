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
	project   string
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
	if event.Snapshot == nil && event.Kind != contracts.EventRunFinished && event.Kind != contracts.EventRunFailed && event.Kind != contracts.EventInputRequested {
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
		case event.Kind == contracts.EventRunFinished && event.RunID != "":
			kind = settledRunNotice(before.Runs, after.Runs, event.RunID)
		case session.Status == contracts.AwaitingInput && previous != contracts.AwaitingInput:
			kind = noticeQuestion
		case session.Status == contracts.Errored && previous != contracts.Errored && (oldIndex >= 0 || event.Kind == contracts.EventRunFailed):
			kind = noticeFailed
		case session.Status == contracts.Idle && (previous == contracts.Working || previous == contracts.AwaitingInput) && session.LastOutcome == "completed":
			kind = noticeCompleted
		}
		if kind != "" {
			var project string
			if index := slices.IndexFunc(after.Projects, func(p contracts.Project) bool { return p.ID == session.ProjectID }); index >= 0 {
				project = after.Projects[index].Name
			}
			notices = append(notices, runNotice{sessionID: session.ID, title: session.Title, project: project, kind: kind})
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
	ctx         context.Context
	cancel      context.CancelFunc
	links       map[string]*notificationLink
	pendingOpen *notificationTarget
	question    mobileQuestionForm
}

func (n *mobileNotifications) start() {
	ctx, cancel := context.WithCancel(context.Background())
	n.ctx, n.cancel = ctx, cancel
	n.links = make(map[string]*notificationLink)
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

func (a *app) hostProjectionChanged() {
	a.hostRevision.Update(func(revision uint64) uint64 { return revision + 1 })
}

func (a *app) bindNotificationLink(l *link) {
	window := a.win
	l.onChanged(func() {
		if window != nil {
			window.Update(func() {
				if a.link != l {
					return
				}
				a.hostProjectionChanged()
				if a.notifications.pendingOpen != nil {
					a.openPendingNotification()
				}
				// The link just became live again: anything written during the
				// gap leaves now, before the person has to think about it.
				a.flushOutbox()
			})
		}
	})
	l.mu.Lock()
	l.runNotices = func(items []runNotice) {
		if window != nil {
			window.Update(func() {
				if a.link == l && a.notifications.links == nil {
					a.receiveRunNotices(items)
				}
			})
		}
	}
	l.mu.Unlock()
}

func (a *app) receiveRunNotices(items []runNotice) {
	a.receiveDeviceRunNotices(a.deviceAddress, items)
}

func (a *app) receiveDeviceRunNotices(address string, items []runNotice) {
	n := &a.notifications
	active := address == a.deviceAddress
	for _, item := range items {
		if active {
			n.remove(item.sessionID)
		}
		if active && item.kind == noticeQuestion {
			if len(n.items) >= maxRunNotices {
				n.items = n.items[1:]
			}
			n.items = append(n.items, item)
		}
		if active && !n.background && a.screen == screenTranscript && a.openSession == item.sessionID &&
			(item.kind == noticeCompleted || item.kind == noticeFailed) {
			continue
		}
		if n.delivery != nil {
			conversation := strings.TrimSpace(item.title)
			if conversation == "" {
				conversation = a.t("Untitled conversation")
			}
			project := strings.TrimSpace(item.project)
			if project == "" {
				project = a.t("No project")
			}
			source := "GCode"
			if host, ok := a.bindings.get(address); ok {
				source = bindingLabel(host)
			}
			options := mygo.NotificationOptions{
				ID: notificationID(address, item), Group: "gcode-sessions",
				Title:    a.t(item.label()),
				Subtitle: source,
				Body:     a.t("%s (Project: %s)", conversation, project),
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
	for _, host := range a.bindings.Hosts {
		if target.device != notificationDevice(host.Host) {
			continue
		}
		if host.Host == a.deviceAddress && a.link.connected() {
			a.notifications.pendingOpen = nil
			a.openRunNotice(runNotice{sessionID: target.sessionID, kind: target.kind})
			a.repaint()
		} else if !target.selecting {
			target.selecting = true
			a.selectDevice(host.Host)
		} else if host.Host != a.deviceAddress {
			a.notifications.pendingOpen = nil
		}
		return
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
