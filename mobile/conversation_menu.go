package main

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

type conversationPanel int

const (
	conversationMore conversationPanel = iota
	conversationAdd
	conversationRename
	conversationArchive
	conversationModel
	conversationUsage
	conversationReasoning
	conversationBranchPicker
	conversationSideChatPicker
	conversationDelete
)

type conversationPanelState struct {
	open      bool
	kind      conversationPanel
	owner     *link
	sessionID string
	title     string
	notice    string
	busy      bool
	panelID   uint64
	branch    conversationBranchState
	copyState string
}

func (a *app) conversationHeader(c *ui.Context, k tokens, back bool) {
	session, exists := a.link.session(a.openSession)
	project := ""
	if exists {
		project = a.link.conversationProjectName(session.ProjectID)
	}
	ui.Row(c).FillWidth().MinHeight(k.ChatHeaderHeight).Shrink(0).
		PaddingX(k.BarEdgeInset).Gap(k.GapSmall).AlignItems(ui.Center).Children(func() {
		if back || session.SubagentType != "" || sideChatParentID(session) != "" {
			barIcon(c.Key("conversation-back"), k, "alt-arrow-left", a.t("Back"), false, a.backFromConversation)
		}
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Center).Children(func() {
			if !session.TitlePlaceholder && session.Title != "" {
				ui.Text(c.Key("conversation-heading"), session.Title).FontSize(k.Title).FontWeight(600).MaxLines(1).Role(ui.RoleHeading).Level(1)
			}
			if project != "" {
				ui.Text(c, project).FontSize(k.Caption).TextColor(k.Muted).MaxLines(1)
			}
		})
		a.sessionWorkspaceEntry(c, k)
		if exists && session.SubagentType == "" {
			barIcon(c.Key("conversation-more"), k, "more-horizontal", a.t("Conversation actions"), false, func() {
				a.openConversationPanel(conversationMore)
			})
		}
	})
}

func (a *app) openComposerAdd() {
	if a.drafting {
		a.pickConversationFiles()
		return
	}
	a.openConversationPanel(conversationAdd)
}

func (a *app) openConversationPanel(kind conversationPanel) {
	session, ok := a.link.session(a.openSession)
	if !ok {
		return
	}
	title := session.Title
	if session.TitlePlaceholder {
		title = ""
	}
	pending := a.chatPanel.branch.pending
	if pending != nil && pending.owner != a.link {
		pending = nil
	}
	a.chatPanel = conversationPanelState{
		branch:    conversationBranchState{pending: pending},
		open:      true,
		kind:      kind,
		owner:     a.link,
		sessionID: session.ID,
		title:     title,
		panelID:   a.chatPanel.panelID + 1,
	}
	a.repaint()
}

func (a *app) conversationSheet(c *ui.Context, k tokens) {
	p := &a.chatPanel
	if p.owner != a.link || p.sessionID != a.openSession || a.screen != screenTranscript {
		p.open = false
	}
	labels := [...]string{
		"Conversation actions", "Add files", "Rename", "Archive conversation",
		"Select model", "Context usage", "Reasoning effort", "Branch chat", "Side chat", "Delete session?",
	}
	title := a.t(labels[p.kind])
	_, height := c.Size()
	_, _, safeBottom, _ := c.SafeArea()
	showTitle := p.kind != conversationMore && p.kind != conversationAdd
	rows := float32(2)
	if p.kind == conversationMore {
		rows = 8
		if p.copyState != "" {
			rows++
		}
		if session, ok := a.link.session(p.sessionID); ok {
			if canBranchConversation(session) {
				rows++
			}
			if a.canOpenSideChatPicker(session) {
				rows++
			}
			if a.callTrajectoryAvailable(session.ID) {
				rows++
			}
		}
	} else if p.kind == conversationDelete {
		rows = 3
	} else if p.kind == conversationSideChatPicker {
		if session, ok := a.link.session(p.sessionID); ok {
			rows = float32(a.sideChatPickerRowCount(session))
		}
	} else if p.kind == conversationBranchPicker && p.branch.pending != nil {
		rows++
	} else if p.open && p.kind == conversationModel {
		rows = float32(min(7, max(1, len(a.link.composerModels()))))
	} else if p.open && p.kind == conversationReasoning {
		rows = float32(min(7, max(1, len(a.currentComposerMetadata().selectedModel.ReasoningLevels))))
	}
	panelHeight := rows*k.RowHeight + k.Section
	if showTitle {
		panelHeight += k.ChatHeaderHeight + k.GapMid
	}
	if p.notice != "" {
		panelHeight += k.RowHeight
	}
	ui.DialogBase(c.Key("conversation-dialog"), &p.open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.33))
		panel.Label(title).Absolute().Left(k.GapMid).Right(k.GapMid).
			Bottom(safeBottom + k.GapMid).Height(min(height*0.85, panelHeight)).
			Background(k.Card).Radius(k.ComposerHeight / 2).Clip()
		ui.Column(c).Fill().PaddingY(k.GapMid).Children(func() {
			if showTitle {
				header := k
				header.Page = k.Card
				phoneBar(c, header, barOptions{Title: title, Trailing: func() {
					barEntry(c.Key("chat-sheet-close"), k, barEntryOptions{Label: a.t("Done"), OnClick: func() { p.open = false }})
				}})
			}
			ui.Scroll(c.Key(p.kind)).Fill().Children(func() {
				ui.Column(c).FillWidth().PaddingX(k.GapMid).Gap(k.GapSmall).Children(func() { a.conversationSheetContent(c, k) })
			})
		})
	})
}

func (a *app) conversationSheetContent(c *ui.Context, k tokens) {
	p := &a.chatPanel
	if p.kind == conversationModel || p.kind == conversationReasoning {
		a.composerPickerRows(c, k)
		return
	}
	session, ok := a.link.session(p.sessionID)
	if !ok || p.owner != a.link {
		return
	}
	online := a.link.connected()
	row := func(key, glyph, label string, action func()) {
		cardRow(c.Key(key), k, cardRowOptions{Glyph: icon(glyph), Label: a.t(label), Disabled: !online, OnClick: action})
	}
	openWorkspace := func() { p.open = false; a.openSessionWorkspace() }
	switch p.kind {
	case conversationUsage:
		usage := a.link.composerMetadata(session.ID).usage
		if usage.Tokens != nil {
			cardRow(c.Key("used-context"), k, cardRowOptions{Label: a.t("Used tokens"), Value: strconv.FormatUint(*usage.Tokens, 10)})
		}
		if usage.HasWindow() {
			cardRow(c.Key("context-window"), k, cardRowOptions{Label: a.t("Context window"), Value: strconv.FormatUint(*usage.Window, 10)})
		}
	case conversationAdd:
		row("phone-files", "smartphone", "Files on this phone", func() { p.open = false; a.pickConversationFiles() })
		row("project-files", "folder", "Browse project files", openWorkspace)
	case conversationRename:
		cardField(c.Key("conversation-title"), k, a.t("Conversation title"), "", &p.title, "")
		name := strings.TrimSpace(p.title)
		actionButton(c.Key("conversation-rename-save"), k, actionOptions{Label: a.t("Save"), Primary: true, Disabled: name == "" || !online || p.busy, OnClick: func() {
			a.sendConversationAction(contracts.Command{Kind: "session.update", Session: &contracts.SessionUpdate{ID: session.ID, Title: &name}})
		}})
		if p.notice != "" {
			cardNote(c, k, p.notice, k.Danger)
		}
	case conversationBranchPicker:
		a.branchPickerRows(c, k, session, online)
	case conversationSideChatPicker:
		a.sideChatPickerRows(c, k, session, online)
	case conversationDelete:
		cardNote(c, k, a.t("Once deleted, this conversation cannot be recovered. To hide it from the list instead, use Archive."), k.Muted)
		actionButton(c.Key("conversation-delete-confirm"), k, actionOptions{Label: a.t("Delete"), Disabled: !online || p.busy, OnClick: func() {
			a.sendConversationAction(contracts.Command{Kind: "session.delete", ID: session.ID})
		}})
		if p.notice != "" {
			cardNote(c, k, p.notice, k.Danger)
		}
	case conversationArchive:
		ui.Text(c, a.t("Archive this conversation?"))
		actionButton(c.Key("conversation-archive-confirm"), k, actionOptions{Label: a.t("Archive"), Primary: true, Disabled: !online || p.busy, OnClick: func() {
			a.sendConversationAction(contracts.Command{Kind: "session.archive", ID: session.ID, Enabled: true})
		}})
		if p.notice != "" {
			cardNote(c, k, p.notice, k.Danger)
		}
	default:
		row("new", "pen", "New conversation", func() { p.open = false; a.createForProject(session.ProjectID) })
		if canBranchConversation(session) {
			cardRow(c.Key("conversation-branch"), k, cardRowOptions{
				Glyph: icon("git-branch"), Label: a.t("Branch chat"), Chevron: true,
				Disabled: !online || p.branch.pending != nil,
				OnClick:  func() { a.openConversationPanel(conversationBranchPicker) },
			})
		}
		if a.canOpenSideChatPicker(session) {
			cardRow(c.Key("conversation-side-chat"), k, cardRowOptions{
				Glyph: icon("chat-round-line"), Label: a.t("Side chat"), Chevron: true,
				OnClick: func() { a.openConversationPanel(conversationSideChatPicker) },
			})
		}
		cardRow(c.Key("conversation-find"), k, cardRowOptions{
			Glyph: icon("magnifer"), Label: a.t("Find in conversation"), OnClick: func() {
				p.open = false
				a.openConversationFind()
			},
		})
		row("browse", "folder", "Browse project files", openWorkspace)
		pin, label := !session.Pinned, "Pin"
		if session.Pinned {
			label = "Unpin"
		}
		row("pin", "pin", label, func() {
			a.sendConversationAction(contracts.Command{Kind: "session.update", Session: &contracts.SessionUpdate{ID: session.ID, Pinned: &pin}})
		})
		row("rename", "pen", "Rename", func() { a.openConversationPanel(conversationRename) })
		cardRow(c.Key("conversation-copy-link"), k, cardRowOptions{
			Glyph: icon("copy"), Label: a.t("Copy session link"), OnClick: func() {
				panelID := p.panelID
				title := session.Title
				if session.TitlePlaceholder || title == "" {
					title = a.t("New conversation")
				}
				ref := contracts.PromptReference{Kind: "session", ID: session.ID, Label: title}
				c.WriteClipboardThen(ref.Markdown(), func(err error) {
					if !p.open || p.panelID != panelID {
						return
					}
					p.copyState = "Copied"
					if err != nil {
						p.copyState = "Copy failed. Try again."
					}
					a.repaint()
				})
			},
		})
		if p.copyState != "" {
			ink := k.Muted
			if p.copyState != "Copied" {
				ink = k.Danger
			}
			cardNote(c.Key("conversation-copy-status"), k, a.t(p.copyState), ink)
		}
		if a.callTrajectoryAvailable(session.ID) {
			row("call-trajectory", "list", "Call trajectory", func() {
				p.open = false
				a.openCallTrajectory(&a.trajectory, session.ID)
			})
		}
		if session.Archived {
			row("restore", "archive-minimalistic", "Restore", func() {
				a.sendConversationAction(contracts.Command{Kind: "session.archive", ID: session.ID})
			})
		} else {
			row("archive", "archive-minimalistic", "Archive", func() { a.openConversationPanel(conversationArchive) })
		}
		row("delete", "trash-bin-minimalistic", "Delete", func() { a.openConversationPanel(conversationDelete) })
		if p.notice != "" {
			cardNote(c, k, p.notice, k.Danger)
		}
	}
}

func conversationActionKeepsPanel(command contracts.Command) bool {
	if command.Kind == "session.archive" || command.Kind == "session.delete" {
		return true
	}
	return command.Kind == "session.update" && command.Session != nil && command.Session.Title != nil
}

func (a *app) settleConversationAction(owner *link, sessionID string, panelID uint64, command contracts.Command, err error) {
	if a.link != owner || a.openSession != sessionID || a.screen != screenTranscript {
		return
	}
	if conversationActionKeepsPanel(command) {
		p := &a.chatPanel
		if !p.open || !p.busy || p.panelID != panelID {
			return
		}
		p.busy = false
		if err != nil {
			p.notice = a.describe(err)
			return
		}
		if command.Session != nil && command.Session.Title != nil && strings.TrimSpace(p.title) != *command.Session.Title {
			return
		}
		p.open = false
		if command.Kind == "session.delete" || command.Kind == "session.archive" && command.Enabled {
			a.backFromConversation()
		}
		return
	}
	if err != nil {
		a.notice = a.describe(err)
	}
}

func (a *app) sendConversationAction(command contracts.Command) {
	p := a.chatPanel
	keepPanel := conversationActionKeepsPanel(command)
	if keepPanel {
		if !p.open || p.busy {
			return
		}
		a.chatPanel.busy = true
		a.chatPanel.notice = ""
	} else {
		a.chatPanel.open = false
	}
	a.notice = ""
	p.owner.mu.Lock()
	connected := p.owner.client != nil
	p.owner.mu.Unlock()
	if !connected {
		if keepPanel {
			a.chatPanel.busy = false
			a.chatPanel.notice = a.describe(fail("Not connected to a host."))
			a.repaint()
			return
		}
		a.notice = a.describe(fail("Not connected to a host."))
		a.repaint()
		return
	}
	a.repaint()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := p.owner.executeConversationAction(ctx, command)
		a.update(func() {
			a.settleConversationAction(p.owner, p.sessionID, p.panelID, command, err)
		})
	}()
}

func (l *link) executeConversationAction(ctx context.Context, command contracts.Command) error {
	l.mu.Lock()
	client := l.client
	l.mu.Unlock()
	if client == nil {
		return fail("Not connected to a host.")
	}
	return client.Execute(ctx, command)
}

func (l *link) conversationProjectName(id string) string {
	if id == "" {
		return ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, project := range l.mirror.state.Projects {
		if project.ID == id {
			return project.Name
		}
	}
	return ""
}
