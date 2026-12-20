package main

import (
	"context"
	"gcode/internal/i18n"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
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
	conversationDelete
	conversationTree
)

type conversationPanelState struct {
	kind      conversationPanel
	owner     *link
	sessionID string
	title     string
	notice    string
	busy      bool
	panelID   uint64
	branch    conversationBranchState
	tree      conversationTreeState
	copyState string
}

func (a *app) conversationHeader(k tokens, back bool) {
	type heading struct {
		title, project   string
		available, child bool
	}
	ui.DynamicOn(func() heading {
		a.hostRevision.Get()
		session, exists := a.link.session(a.openSession)
		if !exists {
			return heading{}
		}
		title := session.Title
		if session.TitlePlaceholder {
			title = ""
		}
		return heading{title, a.link.conversationProjectName(session.ProjectID), true, session.ManagedExecution()}
	}, func(h heading) {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(k.ChatHeaderHeight), s.NoShrink(true), s.Padding(0, k.BarEdgeInset, 0, k.BarEdgeInset), s.Gap(k.GapSmall), s.Align(s.Center)).Children(func() {
			if back || h.child {
				barIcon(k, "alt-arrow-left", a.t("Back"), false, a.backFromConversation)
			}
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center)).Children(func() {
				if h.title != "" {
					ui.Text(h.title).Key("conversation-heading").Style(s.FontSize(k.Title), s.FontWeight(600), s.MaxLines(1)).Role(ui.RoleHeading).Level(1)
				}
				if h.project != "" {
					ui.Text(h.project).Style(s.FontSize(k.Caption), s.TextColor(k.Muted), s.MaxLines(1))
				}
			})
			a.sessionWorkspaceEntry(k)
			if h.available && !h.child {
				barIcon(k, "more-horizontal", a.t("Conversation actions"), false, func() {
					a.openConversationPanel(conversationMore)
				})
			}
		})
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
		kind:      kind,
		owner:     a.link,
		sessionID: session.ID,
		title:     title,
		panelID:   a.chatPanel.panelID + 1,
	}
	a.refreshConversationPanel()
	a.chatPanelOpen.Set(true)
}

func (a *app) refreshConversationPanel() {
	a.chatPanelRevision.Update(func(rev uint64) uint64 { return rev + 1 })
}

type conversationSheetState struct {
	revision uint64
	readings [4]string
}

func (a *app) conversationSheetState() conversationSheetState {
	next := conversationSheetState{revision: a.chatPanelRevision.Get()}
	if a.chatPanel.kind != conversationUsage {
		return next
	}
	a.hostRevision.Get()
	meta := a.link.composerMetadata(a.chatPanel.sessionID)
	if meta.usage.Tokens != nil {
		next.readings[0] = strconv.FormatUint(*meta.usage.Tokens, 10)
	}
	if meta.usage.HasWindow() {
		next.readings[1] = strconv.FormatUint(*meta.usage.Window, 10)
	}
	if t := meta.totals; t.Requests > 0 {
		count := t.Input + t.Output
		text := strconv.FormatInt(count, 10)
		incomplete := t.UnknownUsage > 0 || t.Unrecorded
		if incomplete {
			text = "≥" + text
			if count == 0 {
				text = "—"
			}
		}
		next.readings[2] = text
		next.readings[3] = i18n.EstimatedCost(t.Cost.Amount, t.Cost.Incomplete || incomplete)
	}
	return next
}

func (a *app) conversationSheet(k tokens) {
	c := ui.Current()
	p := &a.chatPanel
	ui.DialogBase(a.chatPanelOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.33)))
		ui.DynamicOn(a.conversationSheetState, func(state conversationSheetState) {
			activeConversation := a.screen == screenTranscript && p.sessionID == a.openSession
			if p.owner != a.link || (!activeConversation && !a.isDraftComposer()) {
				return
			}
			labels := [...]string{
				"Conversation actions", "Add files", "Rename", "Archive conversation",
				"Select model", "Context usage", "Reasoning effort", "Branch chat", "Delete session?", "Conversation tree",
			}
			title := a.t(labels[p.kind])
			showTitle := p.kind != conversationMore && p.kind != conversationAdd
			rows := float32(2)
			if p.kind == conversationMore {
				rows = 8
				if p.copyState != "" {
					rows++
				}
				if session, ok := a.link.session(p.sessionID); ok && session.TopLevel() {
					rows++
					if canBranchConversation(session) {
						rows++
					}
				}
			} else if p.kind == conversationTree {
				rows = p.tree.panelRows(k)
			} else if p.kind == conversationDelete {
				rows = 3
			} else if p.kind == conversationBranchPicker && p.branch.pending != nil {
				rows++
			} else if p.kind == conversationModel {
				rows = float32(min(7, max(1, len(a.composerModels()))))
			} else if p.kind == conversationReasoning {
				rows = float32(min(7, max(1, len(a.currentComposerMetadata().selectedModel.ReasoningLevels))))
			}
			panelHeight := rows*k.RowHeight + k.Section
			if p.kind == conversationUsage {
				panelHeight = 2*k.GapMid - k.GapSmall
				for _, value := range state.readings {
					if value != "" {
						panelHeight += k.RowHeight + k.GapSmall
					}
				}
			}
			if showTitle {
				panelHeight += k.ChatHeaderHeight + k.GapMid
			}
			if p.notice != "" {
				panelHeight += k.RowHeight
			}

			panel.Label(title).Style(s.Position(s.Absolute), s.Left(k.GapMid), s.Right(k.GapMid),
				s.Bottom(func() float32 { return c.SafeArea().Get().Bottom + k.GapMid }),
				s.Height(func() float32 { return min(c.Size().Get().Height*0.85, panelHeight) }),
				s.Background(k.Card), s.Radius(k.ComposerHeight/2), s.Overflow(s.Clip))
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(k.GapMid, 0, k.GapMid, 0)).Children(func() {
				if showTitle {
					header := k
					header.Page = k.Card
					phoneBar(header, barOptions{Title: title, Trailing: func() {
						barEntry(k, barEntryOptions{Label: a.t("Done"), OnClick: func() { a.chatPanelOpen.Set(false) }})
					}})
				}
				ui.ScrollView().Key(p.kind).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Padding(0, k.GapMid, 0, k.GapMid), s.Gap(k.GapSmall)).Children(func() { a.conversationSheetContent(k, state) })
				})
			})
		})
	})
}

func (a *app) conversationSheetContent(k tokens, state conversationSheetState) {
	c := ui.Current()
	p := &a.chatPanel
	if p.kind == conversationModel || p.kind == conversationReasoning {
		a.composerPickerRows(k)
		return
	}
	session, ok := a.link.session(p.sessionID)
	if !ok || p.owner != a.link {
		return
	}
	online := a.link.connected()
	row := func(key, glyph, label string, action func()) {
		cardRow(k, cardRowOptions{Glyph: icon(glyph), Label: a.t(label), Disabled: !online, OnClick: action})
	}
	openWorkspace := func() { a.chatPanelOpen.Set(false); a.openSessionWorkspace() }
	switch p.kind {
	case conversationTree:
		a.conversationTreeRows(k, session, online)
	case conversationUsage:
		for i, label := range [...]string{"Used tokens", "Context window", "Total tokens", "Estimated cost"} {
			if v := state.readings[i]; v != "" {
				cardRow(k, cardRowOptions{Label: a.t(label), Value: v})
			}
		}
	case conversationAdd:
		row("phone-files", "smartphone", "Files on this phone", func() { a.chatPanelOpen.Set(false); a.pickConversationFiles() })
		row("project-files", "folder", "Browse project files", openWorkspace)
	case conversationRename:
		cardField(k, a.t("Conversation title"), "", &p.title, "")
		name := strings.TrimSpace(p.title)
		actionButton(k, actionOptions{Label: a.t("Save"), Primary: true, Disabled: name == "" || !online || p.busy, OnClick: func() {
			a.sendConversationAction(contracts.UpdateSession{ID: session.ID, Title: &name})
		}})
		if p.notice != "" {
			cardNote(k, p.notice, k.Danger)
		}
	case conversationBranchPicker:
		a.branchPickerRows(k, session, online)
	case conversationDelete:
		cardNote(k, a.t("Once deleted, this conversation cannot be recovered."), k.Muted)
		actionButton(k, actionOptions{Label: a.t("Delete"), Disabled: !online || p.busy, OnClick: func() {
			a.sendConversationAction(contracts.DeleteSession{ID: session.ID})
		}})
		if p.notice != "" {
			cardNote(k, p.notice, k.Danger)
		}
	case conversationArchive:
		ui.Text(a.t("Archive this conversation?"))
		actionButton(k, actionOptions{Label: a.t("Archive"), Primary: true, Disabled: !online || p.busy, OnClick: func() {
			a.sendConversationAction(contracts.ArchiveSession{ID: session.ID, Enabled: true})
		}})
		if p.notice != "" {
			cardNote(k, p.notice, k.Danger)
		}
	default:
		row("new", "pen", "New conversation", func() { a.chatPanelOpen.Set(false); a.createForProject(session.ProjectID) })
		if session.TopLevel() {
			cardRow(k, cardRowOptions{
				Glyph: icon("clock-circle"), Label: a.t("Conversation tree"), Chevron: true,
				Disabled: !online, OnClick: a.openConversationTree,
			}).Key("session-tree-open")
		}
		if canBranchConversation(session) {
			cardRow(k, cardRowOptions{
				Glyph: icon("git-branch"), Label: a.t("Branch chat"), Chevron: true,
				Disabled: !online || p.branch.pending != nil,
				OnClick:  func() { a.openConversationPanel(conversationBranchPicker) },
			})
		}
		cardRow(k, cardRowOptions{
			Glyph: icon("magnifer"), Label: a.t("Find in conversation"), OnClick: func() {
				a.chatPanelOpen.Set(false)
				a.openConversationFind()
			},
		})
		row("browse", "folder", "Browse project files", openWorkspace)
		pin, label := !session.Pinned, "Pin"
		if session.Pinned {
			label = "Unpin"
		}
		row("pin", "pin", label, func() {
			a.sendConversationAction(contracts.UpdateSession{ID: session.ID, Pinned: &pin})
		})
		row("rename", "pen", "Rename", func() { a.openConversationPanel(conversationRename) })
		cardRow(k, cardRowOptions{
			Glyph: icon("copy"), Label: a.t("Copy session link"), OnClick: func() {
				panelID := p.panelID
				title := session.Title
				if session.TitlePlaceholder || title == "" {
					title = a.t("New conversation")
				}
				ref := contracts.PromptReference{Kind: "session", ID: session.ID, Label: title}
				c.WriteClipboardThen(ref.Markdown(), func(err error) {
					if !a.chatPanelOpen.Get() || p.panelID != panelID {
						return
					}
					p.copyState = "Copied"
					if err != nil {
						p.copyState = "Copy failed. Try again."
					}
					a.refreshConversationPanel()
				})
			},
		})
		if p.copyState != "" {
			ink := k.Muted
			if p.copyState != "Copied" {
				ink = k.Danger
			}
			cardNote(k, a.t(p.copyState), ink)
		}
		if session.Archived {
			row("restore", "archive-minimalistic", "Restore", func() {
				a.sendConversationAction(contracts.ArchiveSession{ID: session.ID})
			})
		} else {
			row("archive", "archive-minimalistic", "Archive", func() { a.openConversationPanel(conversationArchive) })
		}
		row("delete", "trash-bin-minimalistic", "Delete", func() { a.openConversationPanel(conversationDelete) })
		if p.notice != "" {
			cardNote(k, p.notice, k.Danger)
		}
	}
}

func conversationActionKeepsPanel(operation contracts.Operation) bool {
	switch command := operation.(type) {
	case contracts.ArchiveSession, contracts.DeleteSession:
		return true
	case contracts.UpdateSession:
		return command.Title != nil
	}
	return false
}

func (a *app) settleConversationAction(owner *link, sessionID string, panelID uint64, command contracts.Operation, err error) {
	if a.link != owner || a.openSession != sessionID || a.screen != screenTranscript {
		return
	}
	if conversationActionKeepsPanel(command) {
		p := &a.chatPanel
		if !a.chatPanelOpen.Get() || !p.busy || p.panelID != panelID {
			return
		}
		p.busy = false
		defer a.refreshConversationPanel()
		if err != nil {
			p.notice = a.describe(err)
			return
		}
		if command, ok := command.(contracts.UpdateSession); ok && command.Title != nil && strings.TrimSpace(p.title) != *command.Title {
			return
		}
		a.chatPanelOpen.Set(false)
		_, deleted := command.(contracts.DeleteSession)
		archive, _ := command.(contracts.ArchiveSession)
		if deleted || archive.Enabled {
			a.backFromConversation()
		}
		return
	}
	if err != nil {
		a.notice = a.describe(err)
	}
}

func (a *app) sendConversationAction(command contracts.Operation) {
	p := a.chatPanel
	keepPanel := conversationActionKeepsPanel(command)
	if keepPanel {
		if !a.chatPanelOpen.Get() || p.busy {
			return
		}
		a.chatPanel.busy = true
		a.chatPanel.notice = ""
	} else {
		a.chatPanelOpen.Set(false)
	}
	a.notice = ""
	p.owner.mu.Lock()
	connected := p.owner.client != nil
	p.owner.mu.Unlock()
	if !connected {
		if keepPanel {
			a.chatPanel.busy = false
			a.chatPanel.notice = a.describe(fail("Not connected to a host."))
			a.refreshConversationPanel()
			return
		}
		a.notice = a.describe(fail("Not connected to a host."))
		a.repaint()
		return
	}
	a.refreshConversationPanel()
	host := a.deviceAddress
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := p.owner.executeConversationAction(ctx, command)
		a.update(func() {
			if command, ok := command.(contracts.UpdateSession); err == nil && ok && command.ModelID != nil {
				a.rememberComposerModel(host, *command.ModelID)
			}
			a.settleConversationAction(p.owner, p.sessionID, p.panelID, command, err)
		})
	}()
}

func (l *link) executeConversationAction(ctx context.Context, command contracts.Operation) error {
	l.mu.Lock()
	client := l.client
	l.mu.Unlock()
	if client == nil {
		return fail("Not connected to a host.")
	}
	return command.Apply(ctx, client)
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
