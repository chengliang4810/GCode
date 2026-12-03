package main

import (
	"context"
	"slices"
	"strings"
	"time"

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
	sheet               *chatActionSheet
	retrying            bool
	acceptedRetryRun    string
	acceptedEditMessage string
	movingDrafts        map[*conversationNavigation]bool
}

type chatActionSheet struct {
	open     bool
	kind     chatActionPanel
	queuedID string
	edit     messageEditTarget
	request  contracts.SendRequest
	text     string
	busy     bool
	notice   string
}

func (a *app) chatActions(c *ui.Context) *chatActionState {
	state := ui.Local(c.Root(), "mobile-conversation-actions", func() chatActionState { return chatActionState{} })
	if state.owner != a.link || state.sessionID != a.openSession {
		*state = chatActionState{owner: a.link, sessionID: a.openSession, movingDrafts: state.movingDrafts}
	}
	return state
}

func (a *app) conversationQueue(c *ui.Context, k tokens, status conversationStatus) {
	rows := actionableQueue(status.Queue, a.openSession)
	if len(rows) == 0 || a.isChildConversation() {
		return
	}
	state := a.chatActions(c)
	actionButton(c.Key("conversation-queue"), k, actionOptions{
		Label:   a.t("%d queued", len(rows)),
		OnClick: func() { state.sheet = &chatActionSheet{open: true, kind: chatQueue} },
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

func (a *app) conversationActionSheetOpen(c *ui.Context) bool {
	panel := a.chatActions(c).sheet
	return a.screen == screenTranscript && panel != nil && panel.open
}

func (a *app) conversationActionSheet(c *ui.Context, k tokens) {
	state := a.chatActions(c)
	panel := state.sheet
	if panel == nil || !panel.open {
		return
	}
	if a.screen != screenTranscript || state.sessionID == "" {
		panel.open = false
		return
	}
	if panel.kind == chatEditMessage {
		a.messageEditSheet(c, k, state, panel)
		return
	}
	var queue []contracts.QueuedMessage
	if panel.kind != chatAgents {
		queue = a.link.conversationQueueRows(state.sessionID)
		if panel.kind == chatQueue && len(queue) == 0 {
			panel.open = false
			return
		}
	}
	titles := [...]string{a.t("%d queued", len(queue)), a.t("Message"), a.t("Edit queued message"), a.t("Agents")}
	title := titles[panel.kind]
	phoneBottomSheet(c.Key("conversation-actions-sheet"), k, &panel.open, title, func() {
		phoneBar(c, k, barOptions{Title: title, Trailing: func() {
			barEntry(c.Key("conversation-actions-close"), k, barEntryOptions{
				Label: a.t("Done"), Disabled: panel.busy, OnClick: func() { panel.open = false },
			})
		}})
		ui.Scroll(c.Key(panel.kind)).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().PaddingX(k.PagePadding).Gap(k.GapSmall).Children(func() {
				switch panel.kind {
				case chatAgents:
					a.childConversationRows(c, k, state.sessionID, panel)
				case chatQueue:
					a.queueList(c, k, panel, queue)
				case chatQueueItem, chatQueueEdit:
					if i := slices.IndexFunc(queue, func(row contracts.QueuedMessage) bool { return row.ID == panel.queuedID }); i >= 0 {
						a.queueMessageActions(c, k, state, panel, queue[i])
					} else if !panel.busy && panel.notice == "" {
						cardNote(c, k, a.t(i18n.MessageNoLongerQueued), k.Muted)
					}
				}
				if panel.notice != "" {
					cardNote(c, k, panel.notice, k.Danger)
				}
			})
		})
	})
}

func (a *app) queueList(c *ui.Context, k tokens, panel *chatActionSheet, queue []contracts.QueuedMessage) {
	for _, row := range queue {
		label := strings.Join(strings.Fields(row.Text), " ")
		if label == "" {
			label = a.t("Attachments")
		}
		cardRow(c.Key("queued-message:"+row.ID), k, cardRowOptions{
			Glyph: icon("chat-round-line"), Label: label, Chevron: true,
			OnClick: func() {
				panel.kind, panel.queuedID, panel.notice = chatQueueItem, row.ID, ""
			},
		})
	}
}

func (a *app) queueMessageActions(c *ui.Context, k tokens, state *chatActionState, panel *chatActionSheet, row contracts.QueuedMessage) {
	unavailable := panel.busy || !a.link.connected() || a.isChildConversation()
	if panel.kind == chatQueueEdit {
		ui.TextArea(c.Key("queue-edit-text"), &panel.text).FillWidth().Label(a.t("Message")).Disabled(unavailable)
		if len(row.Attachments) != 0 {
			cardNote(c, k, queueAttachmentNames(row), k.Muted)
		}
		view := a.conversationNavigation(row.SessionID)
		if !queueDraftAvailable(view) {
			cardNote(c, k, a.t(i18n.ClearCurrentDraft), k.Muted)
		}
		empty := strings.TrimSpace(panel.text) == "" && len(row.Attachments) == 0
		actionButton(c.Key("queue-edit-save"), k, actionOptions{
			Label: a.t(i18n.MoveToComposer), Primary: true,
			Disabled: unavailable || empty || !queueDraftAvailable(view),
			OnClick:  func() { a.performQueueAction(state, panel, row, "queue.remove", view) },
		})
		return
	}
	if row.Text != "" {
		cardNote(c, k, row.Text, k.Text)
	}
	if len(row.Attachments) != 0 {
		cardNote(c, k, queueAttachmentNames(row), k.Muted)
	}
	add := func(key, glyph, label string, disabled bool, onClick func()) {
		cardRow(c.Key(key), k, cardRowOptions{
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
		panel.kind, panel.text, panel.notice = chatQueueEdit, row.Text, ""
	})
	if annotated {
		cardNote(c, k, a.t(i18n.EditAnnotationsOnDesktop), k.Muted)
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
	return strings.TrimSpace(view.draft) == "" && len(view.attachments) == 0 &&
		!view.pickingAttachments && !view.sendingAttachments
}

func (a *app) performQueueAction(state *chatActionState, panel *chatActionSheet, row contracts.QueuedMessage, kind string, destination *conversationNavigation) {
	if panel.busy || state.sheet != panel || a.isChildConversation() {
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
	}
	a.repaint()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := owner.executeConversationAction(ctx, contracts.Command{Kind: kind, ID: row.ID, SessionID: sessionID})
		a.update(func() {
			a.settleQueueAction(state, panel, row, destination, err)
			a.repaint()
		})
	}()
}

func (a *app) settleQueueAction(state *chatActionState, panel *chatActionSheet, row contracts.QueuedMessage, destination *conversationNavigation, err error) {
	panel.busy = false
	delete(state.movingDrafts, destination)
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
	destination.draft = panel.text
	destination.attachments = slices.Clone(row.Attachments)
	panel.open = false
}

// queueEditPending locks the composer only while an edit is being moved out
// of the host queue. This also covers dismissing the sheet via system Back.
func (a *app) queueEditPending(c *ui.Context, position *conversationNavigation) bool {
	return a.chatActions(c).movingDrafts[position]
}

func (a *app) conversationRecovery(c *ui.Context, k tokens) {
	if runID := a.link.retryableConversationRun(a.openSession); runID != "" {
		state := a.chatActions(c)
		disabled := !a.link.connected() || state.retrying || state.acceptedRetryRun == runID
		actionButton(c.Key("conversation-retry"), k, actionOptions{
			Label: a.t("Retry response"), Disabled: disabled,
			OnClick: func() { a.retryConversation(state, runID) },
		})
	}
	if len(a.link.childConversations(a.openSession)) != 0 {
		state := a.chatActions(c)
		actionButton(c.Key("conversation-agents"), k, actionOptions{
			Label: a.t("Agents"), OnClick: func() { state.sheet = &chatActionSheet{open: true, kind: chatAgents} },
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

func (a *app) childConversationFooter(c *ui.Context, k tokens) bool {
	if !a.isChildConversation() {
		return false
	}
	cardNote(c.Key("child-conversation-read-only"), k, a.t("Subagent conversations are read-only."), k.Muted)
	return true
}

func (a *app) backFromConversation() {
	session, _ := a.link.session(a.openSession)
	parentID := sideChatParentID(session)
	if session.SubagentType != "" && session.ParentSessionID != session.ID {
		parentID = session.ParentSessionID
	}
	if _, found := a.link.session(parentID); found {
		a.open(parentID)
		return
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

func (a *app) childConversationRows(c *ui.Context, k tokens, parentID string, panel *chatActionSheet) {
	for _, child := range a.link.childConversations(parentID) {
		label := sessionStatusLabel(child, "")
		if label != "" {
			label = a.t(label)
		}
		cardRow(c.Key("child-conversation:"+child.ID), k, cardRowOptions{
			Glyph: icon("bot"), Label: sessionTitle(child), Subtitle: label, Chevron: true,
			OnClick: func() {
				panel.open = false
				a.open(child.ID)
			},
		})
	}
}
