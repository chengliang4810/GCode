package main

import (
	"context"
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

func (a *app) conversationHeader(k tokens, back bool) {
	session, exists := a.link.session(a.openSession)
	project := ""
	if exists {
		project = a.link.conversationProjectName(session.ProjectID)
	}
	// TODO(mygo 1.0): .MinHeight(k.ChatHeaderHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .PaddingX(k.BarEdgeInset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(k.ChatHeaderHeight), s.NoShrink(true), s.Padding(0, k.BarEdgeInset, 0, k.BarEdgeInset), s.Gap(k.GapSmall), s.Align(s.Center)).Children(func() {
		if back || session.SubagentType != "" {
			// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
			barIcon(k, "alt-arrow-left", a.t("Back"), false, a.backFromConversation)
		}
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if !session.TitlePlaceholder && session.Title != "" {
				// TODO(mygo 1.0): .FontSize(k.Title) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(session.Title).Key("conversation-heading").Style(s.FontSize(k.Title), s.FontWeight(600), s.MaxLines(1)).Role(ui.RoleHeading).Level(1)
			}
			if project != "" {
				// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(project).Style(s.FontSize(k.Caption), s.TextColor(k.Muted), s.MaxLines(1))
			}
		})
		a.sessionWorkspaceEntry(k)
		if exists && session.SubagentType == "" {
			// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
			barIcon(k, "more-horizontal", a.t("Conversation actions"), false, func() {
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

func (a *app) conversationSheet(k tokens) {
	c := ui.Current()
	p := &a.chatPanel
	if p.owner != a.link || p.sessionID != a.openSession || a.screen != screenTranscript {
		p.open = false
	}
	labels := [...]string{
		"Conversation actions", "Add files", "Rename", "Archive conversation",
		"Select model", "Context usage", "Reasoning effort", "Branch chat", "Delete session?",
	}
	title := a.t(labels[p.kind])
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	// TODO(mygo 1.0): c.SafeArea() returns a ui.Reader[ui.Insets] in 1.0: read it with Get in a binding to follow it
	_, _, safeBottom, _ := c.SafeArea()
	showTitle := p.kind != conversationMore && p.kind != conversationAdd
	rows := float32(2)
	if p.kind == conversationMore {
		rows = 8
		if p.copyState != "" {
			rows++
		}
		if session, ok := a.link.session(p.sessionID); ok && canBranchConversation(session) {
			rows++
		}
	} else if p.kind == conversationDelete {
		rows = 3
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
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep p.open in a *ui.Signal and pass it
	ui.DialogBase(&p.open, func(backdrop, panel ui.Element) {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		backdrop.Background(s.RGBA(0, 0, 0, 0.33))
		// TODO(mygo 1.0): .Clip is an attribute now: put s.Overflow(s.Clip) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Bottom is an attribute now: put s.Bottom(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Absolute is an attribute now: put s.Position(s.Absolute) in the element's Style, given a signal or a function of the state
		panel.Label(title).Absolute().Left(k.GapMid).Right(k.GapMid).
			Bottom(safeBottom + k.GapMid).Height(min(height*0.85, panelHeight)).
			Background(k.Card).Radius(k.ComposerHeight / 2).Clip()
		// TODO(mygo 1.0): .PaddingY(k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(k.GapMid, 0, k.GapMid, 0)).Children(func() {
			if showTitle {
				header := k
				header.Page = k.Card
				phoneBar(header, barOptions{Title: title, Trailing: func() {
					// TODO(mygo 1.0): barEntry no longer takes a context: give the key to the element it makes with .Key
					barEntry(k, barEntryOptions{Label: a.t("Done"), OnClick: func() { p.open = false }})
				}})
			}
			ui.ScrollView().Key(p.kind).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				// TODO(mygo 1.0): .PaddingX(k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(s.Width(s.Fill), s.Padding(0, k.GapMid, 0, k.GapMid), s.Gap(k.GapSmall)).Children(func() { a.conversationSheetContent(k) })
			})
		})
	}).Key("conversation-dialog")

}

func (a *app) conversationSheetContent(k tokens) {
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
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{Glyph: icon(glyph), Label: a.t(label), Disabled: !online, OnClick: action})
	}
	openWorkspace := func() { p.open = false; a.openSessionWorkspace() }
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch p.kind {
	case conversationUsage:
		usage := a.link.composerMetadata(session.ID).usage
		if usage.Tokens != nil {
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{Label: a.t("Used tokens"), Value: strconv.FormatUint(*usage.Tokens, 10)})
		}
		if usage.HasWindow() {
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{Label: a.t("Context window"), Value: strconv.FormatUint(*usage.Window, 10)})
		}
	case conversationAdd:
		row("phone-files", "smartphone", "Files on this phone", func() { p.open = false; a.pickConversationFiles() })
		row("project-files", "folder", "Browse project files", openWorkspace)
	case conversationRename:
		// TODO(mygo 1.0): cardField no longer takes a context: give the key to the element it makes with .Key
		cardField(k, a.t("Conversation title"), "", &p.title, "")
		name := strings.TrimSpace(p.title)
		// TODO(mygo 1.0): actionButton no longer takes a context: give the key to the element it makes with .Key
		actionButton(k, actionOptions{Label: a.t("Save"), Primary: true, Disabled: name == "" || !online || p.busy, OnClick: func() {
			a.sendConversationAction(contracts.Command{Kind: "session.update", Session: &contracts.SessionUpdate{ID: session.ID, Title: &name}})
		}})
		if p.notice != "" {
			cardNote(k, p.notice, k.Danger)
		}
	case conversationBranchPicker:
		a.branchPickerRows(k, session, online)
	case conversationDelete:
		cardNote(k, a.t("Once deleted, this conversation cannot be recovered. To hide it from the list instead, use Archive."), k.Muted)
		// TODO(mygo 1.0): actionButton no longer takes a context: give the key to the element it makes with .Key
		actionButton(k, actionOptions{Label: a.t("Delete"), Disabled: !online || p.busy, OnClick: func() {
			a.sendConversationAction(contracts.Command{Kind: "session.delete", ID: session.ID})
		}})
		if p.notice != "" {
			cardNote(k, p.notice, k.Danger)
		}
	case conversationArchive:
		ui.Text(a.t("Archive this conversation?"))
		// TODO(mygo 1.0): actionButton no longer takes a context: give the key to the element it makes with .Key
		actionButton(k, actionOptions{Label: a.t("Archive"), Primary: true, Disabled: !online || p.busy, OnClick: func() {
			a.sendConversationAction(contracts.Command{Kind: "session.archive", ID: session.ID, Enabled: true})
		}})
		if p.notice != "" {
			cardNote(k, p.notice, k.Danger)
		}
	default:
		row("new", "pen", "New conversation", func() { p.open = false; a.createForProject(session.ProjectID) })
		if canBranchConversation(session) {
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{
				Glyph: icon("git-branch"), Label: a.t("Branch chat"), Chevron: true,
				Disabled: !online || p.branch.pending != nil,
				OnClick:  func() { a.openConversationPanel(conversationBranchPicker) },
			})
		}
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{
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
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{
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
			// TODO(mygo 1.0): cardNote no longer takes a context: give the key to the element it makes with .Key
			cardNote(k, a.t(p.copyState), ink)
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
			cardNote(k, p.notice, k.Danger)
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
	host := a.deviceAddress
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := p.owner.executeConversationAction(ctx, command)
		a.update(func() {
			if err == nil && command.Kind == "session.update" && command.Session != nil && command.Session.ModelID != nil {
				a.rememberComposerModel(host, *command.Session.ModelID)
			}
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
