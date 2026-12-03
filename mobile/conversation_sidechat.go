package main

import (
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

func canCreateSideChat(session contracts.Session) bool {
	return session.ID != "" && !session.Archived && session.SubagentType == ""
}

func sideChatParentID(session contracts.Session) string {
	if session.ID != "" && session.SideChat && session.SubagentType == "" && session.ParentSessionID != session.ID {
		return session.ParentSessionID
	}
	return ""
}

func (l *link) sideChats(parentID string) []contracts.Session {
	if parentID == "" {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	var children []contracts.Session
	for _, session := range l.mirror.state.Sessions {
		if !session.Archived && sideChatParentID(session) == parentID {
			children = append(children, session)
		}
	}
	return children
}

func (a *app) canOpenSideChatPicker(session contracts.Session) bool {
	return canCreateSideChat(session) || session.SubagentType == "" && len(a.link.sideChats(session.ID)) != 0
}

func (a *app) sideChatPickerRowCount(session contracts.Session) int {
	rows := len(a.link.sideChats(session.ID))
	if canCreateSideChat(session) {
		rows++
	}
	if a.chatPanel.branch.pending != nil {
		rows++
	}
	return min(7, max(2, rows))
}

func (a *app) sideChatPickerRows(c *ui.Context, k tokens, session contracts.Session, online bool) {
	p := &a.chatPanel
	panelID, kind := p.panelID, p.kind
	busy := p.branch.pending != nil
	if canCreateSideChat(session) {
		cardRow(c.Key("side-chat-new"), k, cardRowOptions{
			Glyph: icon("plus"), Label: a.t("New"), Disabled: busy || !online,
			OnClick: func() { a.submitSideChat(panelID, kind) },
		})
	}
	for _, child := range a.link.sideChats(session.ID) {
		label := sessionStatusLabel(child, "")
		if label != "" {
			label = a.t(label)
		}
		cardRow(c.Key("side-chat:"+child.ID), k, cardRowOptions{
			Glyph: icon("chat-round-line"), Label: sessionTitle(child), Subtitle: label, Chevron: true,
			OnClick: func() { a.openSideChat(panelID, kind, child.ID) },
		})
	}
	if busy {
		cardNote(c.Key("side-chat-pending"), k, a.t("Creating…"), k.Muted)
	}
	if p.notice != "" {
		cardNote(c.Key("side-chat-error"), k, p.notice, k.Danger)
	}
}

func (a *app) submitSideChat(panelID uint64, kind conversationPanel) {
	p := &a.chatPanel
	if !a.ownsRelatedConversationPicker(panelID, kind) || p.branch.pending != nil {
		return
	}
	parent, _ := p.owner.session(p.sessionID)
	if !canCreateSideChat(parent) {
		return
	}
	command := contracts.Command{Kind: "session.sidechat", SessionID: parent.ID, Name: a.t("Side chat")}
	a.submitRelatedConversation(command, &p.branch.sideChatRequestID)
}

func (a *app) openSideChat(panelID uint64, kind conversationPanel, childID string) {
	p := &a.chatPanel
	if !a.ownsRelatedConversationPicker(panelID, kind) {
		return
	}
	child, ok := p.owner.session(childID)
	if !ok || child.Archived || sideChatParentID(child) != p.sessionID {
		return
	}
	p.open = false
	a.open(child.ID)
}
