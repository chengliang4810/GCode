package main

import (
	"context"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

type chatActionPanel int

const (
	chatQueue chatActionPanel = iota
	chatQueueItem
	chatQueueEdit
	chatAgents
	chatEditMessage
)

type chatActionState struct {
	owner               *link
	sessionID           string
	sheet               *ui.Signal[*chatActionSheet]
	retrying            bool
	acceptedRetryRun    string
	acceptedEditMessage *ui.Signal[string]
	movingDrafts        map[*conversationNavigation]bool
}

type chatActionSheet struct {
	open     *ui.Signal[bool]
	revision *ui.Signal[uint64]
	kind     chatActionPanel
	queuedID string
	edit     messageEditTarget
	request  contracts.SendRequest
	text     *ui.Signal[string]
	busy     bool
	notice   string
}

func (a *app) chatActions() *chatActionState {
	state := &a.actionState
	if state.sheet == nil {
		state.sheet = ui.NewSignal[*chatActionSheet](nil)
	}
	if state.owner != a.link || state.sessionID != a.openSession {
		state.sheet.Set(nil)
		*state = chatActionState{owner: a.link, sessionID: a.openSession, sheet: state.sheet, acceptedEditMessage: ui.NewSignal(""), movingDrafts: state.movingDrafts}
	}
	return state
}

func (a *app) conversationQueue(k tokens, status conversationStatus) {
	rows := actionableQueue(status.Queue, a.openSession)
	if len(rows) == 0 || a.isChildConversation() {
		return
	}
	state := a.chatActions()
	// TODO(mygo 1.0): actionButton no longer takes a context: give the key to the element it makes with .Key
	actionButton(k, actionOptions{
		Label:   a.t("%d queued", len(rows)),
		OnClick: func() { state.show(chatActionSheet{kind: chatQueue}) },
	})
}

// Runtime inputs and steering already visible in the transcript are not
// editable pending messages.
func actionableQueue(queue []contracts.QueuedMessage, sessionID string) []contracts.QueuedMessage {
	return slices.DeleteFunc(slices.Clone(queue), func(row contracts.QueuedMessage) bool {
		return row.SessionID != sessionID || !actionableQueueRow(row)
	})
}

func actionableQueueRow(row contracts.QueuedMessage) bool {
	if row.ID == "" || row.Delivery == "steer" {
		return false
	}
	switch row.Source {
	case "subagent", "hook", contracts.WorkflowResultSource:
		return false
	default:
		return true
	}
}

func (l *link) conversationQueueRows(sessionID string) []contracts.QueuedMessage {
	l.mu.Lock()
	defer l.mu.Unlock()
	return actionableQueue(l.mirror.state.Queue, sessionID)
}

func (a *app) conversationActionSheetOpen() bool {
	panel := a.chatActions().sheet.Peek()
	return a.screen == screenTranscript && panel != nil && panel.open.Get()
}

func (state *chatActionState) show(panel chatActionSheet) {
	panel.open = ui.NewSignal(true)
	panel.revision = ui.NewSignal(uint64(0))
	state.sheet.Set(&panel)
}

func (panel *chatActionSheet) changed() {
	panel.revision.Update(func(revision uint64) uint64 { return revision + 1 })
}

func (a *app) conversationActionSheet(k tokens) {
	state := a.chatActions()
	ui.DynamicOn(state.sheet.Get, func(panel *chatActionSheet) {
		if panel == nil {
			return
		}
		ui.DynamicOn(panel.revision.Get, func(_ uint64) {
			a.showConversationActionSheet(k, state, panel)
		})
	})
}

func (a *app) showConversationActionSheet(k tokens, state *chatActionState, panel *chatActionSheet) {
	if panel == nil || !panel.open.Peek() {
		return
	}
	if a.screen != screenTranscript || state.sessionID == "" {
		panel.open.Set(false)
		return
	}
	if panel.kind == chatEditMessage {
		a.messageEditSheet(k, state, panel)
		return
	}
	var queue []contracts.QueuedMessage
	if panel.kind != chatAgents {
		queue = a.link.conversationQueueRows(state.sessionID)
		if panel.kind == chatQueue && len(queue) == 0 {
			panel.open.Set(false)
			return
		}
	}
	titles := [...]string{a.t("%d queued", len(queue)), a.t("Message"), a.t("Edit queued message"), a.t("Agents")}
	title := titles[panel.kind]
	phoneBottomSheet(k, panel.open, title, func() {
		phoneBar(k, barOptions{Title: title, Trailing: func() {
			// TODO(mygo 1.0): barEntry no longer takes a context: give the key to the element it makes with .Key
			barEntry(k, barEntryOptions{
				Label: a.t("Done"), Disabled: panel.busy, OnClick: func() { panel.open.Set(false) },
			})
		}})
		ui.ScrollView().Key(panel.kind).Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Children(func() {
			// TODO(mygo 1.0): .PaddingX(k.PagePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, k.PagePadding, 0, k.PagePadding), s.Gap(k.GapSmall)).Children(func() {
				switch panel.kind {
				case chatAgents:
					a.childConversationRows(k, state.sessionID, panel)
				case chatQueue:
					a.queueList(k, panel, queue)
				case chatQueueItem, chatQueueEdit:
					if i := slices.IndexFunc(queue, func(row contracts.QueuedMessage) bool { return row.ID == panel.queuedID }); i >= 0 {
						a.queueMessageActions(k, state, panel, queue[i])
					} else if !panel.busy && panel.notice == "" {
						cardNote(k, a.t(i18n.MessageNoLongerQueued), k.Muted)
					}
				}
				if panel.notice != "" {
					cardNote(k, panel.notice, k.Danger)
				}
			})
		})
	})
}

func (a *app) queueList(k tokens, panel *chatActionSheet, queue []contracts.QueuedMessage) {
	for _, row := range queue {
		label := strings.Join(strings.Fields(row.Text), " ")
		if label == "" {
			label = a.t("Attachments")
		}
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{
			Glyph: icon("chat-round-line"), Label: label, Chevron: true,
			OnClick: func() {
				panel.kind, panel.queuedID, panel.notice = chatQueueItem, row.ID, ""
				panel.changed()
			},
		})
	}
}

func (a *app) queueMessageActions(k tokens, state *chatActionState, panel *chatActionSheet, row contracts.QueuedMessage) {
	unavailable := panel.busy || !a.link.connected() || a.isChildConversation()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if panel.kind == chatQueueEdit {
		ui.TextArea(panel.text).Key("queue-edit-text").Style(s.Width(s.Fill)).Label(a.t("Message")).Disabled(unavailable)
		if len(row.Attachments) != 0 {
			cardNote(k, queueAttachmentNames(row), k.Muted)
		}
		view := a.conversationNavigation(row.SessionID)
		ui.Show(func() bool { return !queueDraftAvailable(view) }, func() {
			cardNote(k, a.t(i18n.ClearCurrentDraft), k.Muted)
		})
		ui.DynamicOn(func() bool {
			empty := strings.TrimSpace(panel.text.Get()) == "" && len(row.Attachments) == 0
			return unavailable || empty || !queueDraftAvailable(view)
		}, func(disabled bool) {
			actionButton(k, actionOptions{
				Label: a.t(i18n.MoveToComposer), Primary: true, Disabled: disabled,
				OnClick: func() { a.performQueueAction(state, panel, row, "queue.remove", view) },
			})
		})
		return
	}
	if row.Text != "" {
		cardNote(k, row.Text, k.Text)
	}
	if len(row.Attachments) != 0 {
		cardNote(k, queueAttachmentNames(row), k.Muted)
	}
	add := func(key, glyph, label string, disabled bool, onClick func()) {
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{
			Glyph: icon(glyph), Label: a.t(label), Disabled: unavailable || disabled, OnClick: onClick,
		})
	}
	running, stopping := a.link.runState(state.sessionID)
	add("queue-send", "arrow-up", "Send now (interrupt)", stopping, func() {
		a.performQueueAction(state, panel, row, "queue.send", nil)
	})
	if running {
		add("queue-steer", "arrow-up", "Send as steering", stopping, func() {
			a.performQueueAction(state, panel, row, "queue.steer", nil)
		})
	}
	annotated := len(row.Annotations) != 0
	add("queue-edit", "pen", "Edit queued message", annotated, func() {
		panel.kind, panel.text, panel.notice = chatQueueEdit, ui.NewSignal(row.Text), ""
		panel.changed()
	})
	if annotated {
		cardNote(k, a.t(i18n.EditAnnotationsOnDesktop), k.Muted)
	}
	add("queue-remove", "trash-bin-minimalistic", "Remove queued message", false, func() {
		a.performQueueAction(state, panel, row, "queue.remove", nil)
	})
}

func queueAttachmentNames(row contracts.QueuedMessage) string {
	names := make([]string, 0, len(row.Attachments))
	for _, attachment := range row.Attachments {
		names = append(names, attachment.Name)
	}
	return strings.Join(names, ", ")
}

func queueDraftAvailable(view *conversationNavigation) bool {
	view.composerChanges().Get()
	return strings.TrimSpace(view.draftSignal().Get()) == "" && len(view.attachments) == 0 &&
		!view.pickingAttachments && !view.sendingAttachments
}

func (a *app) performQueueAction(state *chatActionState, panel *chatActionSheet, row contracts.QueuedMessage, kind string, destination *conversationNavigation) {
	if panel.busy || state.sheet.Peek() != panel || a.isChildConversation() {
		return
	}
	owner := a.link
	sessionID := a.openSession
	queue := owner.conversationQueueRows(sessionID)
	index := slices.IndexFunc(queue, func(item contracts.QueuedMessage) bool { return item.ID == row.ID })
	if index < 0 || destination != nil && !queueDraftAvailable(destination) {
		return
	}
	row = queue[index]
	panel.busy, panel.notice = true, ""
	if destination != nil {
		if state.movingDrafts == nil {
			state.movingDrafts = make(map[*conversationNavigation]bool)
		}
		state.movingDrafts[destination] = true
		destination.composerChanged()
	}
	panel.changed()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := owner.executeConversationAction(ctx, contracts.Command{Kind: kind, ID: row.ID, SessionID: sessionID})
		a.update(func() {
			a.settleQueueAction(state, panel, row, destination, err)
		})
	}()
}

func (a *app) settleQueueAction(state *chatActionState, panel *chatActionSheet, row contracts.QueuedMessage, destination *conversationNavigation, err error) {
	defer panel.changed()
	panel.busy = false
	delete(state.movingDrafts, destination)
	if destination != nil {
		defer destination.composerChanged()
	}
	if err != nil {
		panel.notice = a.describe(err)
		return
	}
	if destination == nil {
		panel.kind = chatQueue
		return
	}
	// The host accepted the removal. Keep the edited text and its attachments
	// in the conversation's own draft, even after navigation.
	destination.draftSignal().Set(panel.text.Peek())
	destination.attachments = slices.Clone(row.Attachments)
	panel.open.Set(false)
}

// queueEditPending locks the composer only while an edit is being moved out
// of the host queue. This also covers dismissing the sheet via system Back.
func (a *app) queueEditPending(position *conversationNavigation) bool {
	return a.chatActions().movingDrafts[position]
}

func (a *app) conversationRecovery(k tokens) {
	if runID := a.link.retryableConversationRun(a.openSession); runID != "" {
		state := a.chatActions()
		disabled := !a.link.connected() || state.retrying || state.acceptedRetryRun == runID
		// TODO(mygo 1.0): actionButton no longer takes a context: give the key to the element it makes with .Key
		actionButton(k, actionOptions{
			Label: a.t("Retry response"), Disabled: disabled,
			OnClick: func() { a.retryConversation(state, runID) },
		})
	}
	if len(a.link.childConversations(a.openSession)) != 0 {
		state := a.chatActions()
		// TODO(mygo 1.0): actionButton no longer takes a context: give the key to the element it makes with .Key
		actionButton(k, actionOptions{
			Label: a.t("Agents"), OnClick: func() { state.show(chatActionSheet{kind: chatAgents}) },
		})
	}
}

func (l *link) retryableConversationRun(sessionID string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return retryableRunID(l.mirror.state, sessionID)
}

func retryableRunID(state contracts.Snapshot, sessionID string) string {
	if sessionID == "" {
		return ""
	}
	i := slices.IndexFunc(state.Sessions, func(session contracts.Session) bool { return session.ID == sessionID })
	if i < 0 {
		return ""
	}
	session := state.Sessions[i]
	if session.SubagentType != "" || session.Archived || session.Status == contracts.Working || session.Status == contracts.AwaitingInput {
		return ""
	}
	var latest contracts.Run
	for _, run := range state.Runs {
		if run.SessionID != sessionID {
			continue
		}
		switch run.Status {
		case contracts.RunStatusRunning, contracts.RunStatusStopping:
			return ""
		}
		if latest.ID == "" || !run.StartedAt.Before(latest.StartedAt) {
			latest = run
		}
	}
	if latest.Status == contracts.RunStatusFailed || latest.Status == contracts.RunStatusInterrupted {
		return latest.ID
	}
	return ""
}

func (a *app) retryConversation(state *chatActionState, runID string) {
	owner, sessionID := a.link, a.openSession
	if state.retrying || state.acceptedRetryRun == runID || owner.retryableConversationRun(sessionID) != runID {
		return
	}
	state.retrying = true
	a.notice = ""
	a.repaint()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := owner.executeConversationAction(ctx, contracts.Command{Kind: "message.retry", SessionID: sessionID})
		a.update(func() {
			if state.owner != owner || state.sessionID != sessionID || a.link != owner || a.openSession != sessionID {
				return
			}
			state.retrying = false
			if err != nil {
				a.notice = a.describe(err)
			} else {
				state.acceptedRetryRun = runID
			}
			a.repaint()
		})
	}()
}

func (a *app) isChildConversation() bool {
	session, ok := a.link.session(a.openSession)
	return ok && session.SubagentType != ""
}

func (a *app) childConversationFooter(k tokens) bool {
	if !a.isChildConversation() {
		return false
	}
	// TODO(mygo 1.0): cardNote no longer takes a context: give the key to the element it makes with .Key
	cardNote(k, a.t("Subagent conversations are read-only."), k.Muted)
	return true
}

func (a *app) backFromConversation() {
	session, _ := a.link.session(a.openSession)
	if session.SubagentType != "" && session.ParentSessionID != session.ID {
		if _, found := a.link.session(session.ParentSessionID); found {
			a.open(session.ParentSessionID)
			return
		}
	}
	a.back()
}

func (l *link) childConversations(parentID string) []contracts.Session {
	if parentID == "" {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	var children []contracts.Session
	for _, session := range l.mirror.state.Sessions {
		if session.ParentSessionID == parentID && session.SubagentType != "" && session.SubagentType != contracts.SubagentWorkflow {
			children = append(children, session)
		}
	}
	return children
}

func (a *app) childConversationRows(k tokens, parentID string, panel *chatActionSheet) {
	for _, child := range a.link.childConversations(parentID) {
		status := sessionStatusLabel(child, "")
		// TODO(mygo 1.0): conversationRow no longer takes a context: give the key to the element it makes with .Key
		conversationRow(k, rowOptions{
			Title: sessionTitle(child), Status: status, StatusReading: a.t(status), Online: a.link.connected(),
			OnClick: func() {
				panel.open.Set(false)
				a.open(child.ID)
			},
		})
	}
}
