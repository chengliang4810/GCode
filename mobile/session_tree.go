package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/session/tree"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const sessionTreePageSize = 5

type conversationTreeState struct {
	rows           []tree.Row
	selected, leaf string
	anchor         int
	fork           tree.Fork
}

func (s conversationTreeState) panelRows(k tokens) float32 {
	if len(s.rows) == 0 {
		return 2
	}
	n := float32(min(len(s.rows), sessionTreePageSize))
	height := n*(k.RowTallHeight+k.GapSmall) + 2*(k.RowHeight+k.GapSmall)
	if len(s.rows) > sessionTreePageSize {
		height += k.TapTarget + k.GapSmall
	}
	return height / k.RowHeight
}

func (a *app) openConversationTree() {
	a.openConversationPanel(conversationTree)
	if a.chatPanel.kind != conversationTree {
		return
	}
	id := a.chatPanel.sessionID
	var content conversationTreeState
	a.runConversationTree(func(ctx context.Context, service tree.Service) error {
		view, err := service.SessionTree(ctx, id)
		if err != nil {
			return err
		}
		content = conversationTreeState{rows: view.Rows(), leaf: view.LeafID, selected: view.LeafID}
		if i := slices.IndexFunc(content.rows, func(row tree.Row) bool { return row.ID == view.LeafID }); i >= 0 {
			content.anchor = i
		}
		return nil
	}, func() { a.chatPanel.tree = content })
}

func (a *app) runConversationTree(work func(context.Context, tree.Service) error, apply func()) {
	p := &a.chatPanel
	panel, owner := p.panelID, p.owner
	if owner == nil || p.busy || !a.ownsRelatedConversationPicker(panel, conversationTree) {
		return
	}
	owner.mu.Lock()
	client, conn := owner.client, owner.conn
	owner.mu.Unlock()
	if client == nil || conn == nil || conn.Err() != nil {
		p.notice = a.t("Not connected to a host.")
		a.refreshConversationPanel()
		return
	}
	p.busy, p.notice = true, ""
	a.refreshConversationPanel()
	a.deviceWork(func() {
		err := work(conn, client)
		a.update(func() {
			if !a.ownsRelatedConversationPicker(panel, conversationTree) || a.link != owner {
				return
			}
			p.busy = false
			defer a.refreshConversationPanel()
			if err != nil {
				p.notice = a.describe(err)
				if errors.Is(err, tree.ErrBusy) {
					p.notice = a.t("Finish the current task before switching messages.")
				}
				return
			}
			if conn.Err() != nil {
				p.notice = a.t("Not connected to a host.")
				return
			}
			apply()
		})
	})
}

func (a *app) conversationTreeRows(k tokens, session contracts.Session, online bool) {
	p := &a.chatPanel
	state := &p.tree
	if p.notice != "" {
		cardNote(k, p.notice, k.Danger)
	}
	if len(state.rows) == 0 {
		switch {
		case p.busy:
			cardNote(k, a.t("Loading"), k.Muted)
		case p.notice != "":
			actionButton(k, actionOptions{Label: a.t("Retry"), OnClick: a.openConversationTree, Disabled: !online}).Key("session-tree-retry")
		default:
			cardNote(k, a.t("No messages yet"), k.Muted)
		}
		return
	}
	size := ui.Current().Size()
	ui.DynamicOn(func() int {
		height := size.Get().Height*0.85 - k.Section - k.ChatHeaderHeight - k.GapMid - 2*(k.RowHeight+k.GapSmall)
		row := k.RowTallHeight + k.GapSmall
		if len(state.rows) > sessionTreePageSize || float32(len(state.rows))*row > height {
			height -= k.TapTarget + k.GapSmall
		}
		return max(1, min(sessionTreePageSize, int(height/row)))
	}, func(pageSize int) { a.conversationTreePage(k, session, online, pageSize) })
}

func (a *app) conversationTreePage(k tokens, session contracts.Session, online bool, pageSize int) {
	p := &a.chatPanel
	state := &p.tree
	disabled := p.busy || !online
	current := state.anchor / pageSize
	pages := (len(state.rows) + pageSize - 1) / pageSize
	if pages > 1 {
		change := func(page int) {
			if page < 0 || page >= pages || p.busy {
				return
			}
			state.anchor = page * pageSize
			a.refreshConversationPanel()
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			barIconBase(k, "arrow-up", a.t("Previous page"), current == 0 || p.busy).Key("session-tree-prev").OnClick(func() { change(current - 1) })
			ui.Text(fmt.Sprintf("%d / %d", current+1, pages))
			barIconBase(k, "arrow-down", a.t("Next page"), current+1 == pages || p.busy).Key("session-tree-next").OnClick(func() { change(current + 1) })
		})
	}
	start := current * pageSize
	visible := state.rows[start:min(len(state.rows), start+pageSize)]
	for i, row := range visible {
		role, glyph := a.t("Agent"), "chat-round-line"
		if row.Role == "user" {
			role, glyph = a.t("You"), "pen"
		}
		if row.Branch {
			glyph = "git-branch"
		}
		if row.ID == state.leaf {
			role = a.t("Current message") + " · " + role
		}
		title := row.Text
		if title == "" {
			title = role
		}
		if !row.CreatedAt.IsZero() {
			role += " · " + row.CreatedAt.Local().Format("01-02 15:04")
		}
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, 0, 0, float32(min(4, row.Depth))*k.GapSmall)).Children(func() {
			cardRow(k, cardRowOptions{
				Glyph: icon(glyph), Label: title, Subtitle: role, Chosen: state.selected == row.ID, Radio: true, Disabled: disabled,
				OnClick: func() { state.selected, state.anchor = row.ID, start+i; p.notice = ""; a.refreshConversationPanel() },
			}).Key("session-tree-node:" + row.ID)
		})
	}
	disabled = disabled || !slices.ContainsFunc(visible, func(row tree.Row) bool { return row.ID == state.selected })
	actionButton(k, actionOptions{Label: a.t("Switch to this message"), Primary: true, Disabled: disabled || state.leaf == state.selected, OnClick: func() { a.applyConversationTree(session, false) }}).Key("session-tree-switch")
	if canBranchConversation(session) {
		actionButton(k, actionOptions{Label: a.t("Branch from here"), Disabled: disabled, OnClick: func() { a.applyConversationTree(session, true) }}).Key("session-tree-fork")
	}
}

func (a *app) applyConversationTree(session contracts.Session, fork bool) {
	state := &a.chatPanel.tree
	selected := state.selected
	if selected == "" {
		return
	}
	if fork && state.fork.NodeID != selected {
		state.fork = tree.Fork{SessionID: session.ID, NodeID: selected, RequestID: "branch:" + rand.Text(), Title: a.t("Branch of %s", sessionTitle(session))}
	}
	request := state.fork
	var child string
	a.runConversationTree(func(ctx context.Context, service tree.Service) error {
		if !fork {
			return service.SwitchSessionNode(ctx, session.ID, selected)
		}
		var err error
		child, err = service.ForkSessionNode(ctx, request)
		return err
	}, func() {
		a.chatPanelOpen.Set(false)
		if child != "" {
			a.open(child)
		}
	})
}
