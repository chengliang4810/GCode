package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gcode/internal/i18n"
	"gcode/internal/mobilegate"
	"gcode/internal/transcript"
)

// t translates one interface message. The desktop and the phone share the
// catalog in internal/i18n, so the same sentence reads the same on both.
func (a *app) t(message string, args ...any) string {
	return i18n.In(a.language, message, args...)
}

// linkText is what the screen says about the connection right now.
func (a *app) linkText() string {
	phase, problem, frames := a.link.state()
	if phase == phaseLost && a.link.attached() {
		// The subscriber is retrying. Saying so is enough; naming the failure
		// would put a sentence on screen for every blip the retry closes.
		return a.t("Connecting to the host…")
	}
	switch phase {
	case phaseConnecting:
		return a.t("Connecting to the host…")
	case phaseLive:
		return a.t("Connected. %d frames received.", frames)
	case phaseLost:
		// The reason is the sentence: "disconnected" alone says nothing a person
		// can act on, and describing the failure already names what went wrong.
		if problem != nil {
			return a.describe(problem)
		}
		return a.t("Disconnected.")
	default:
		if a.notice != "" {
			return a.notice
		}
		return a.t("Not connected.")
	}
}

// tabView is the frame every destination shares: the screen's own top bar and
// content above, the phone's three destinations below. Keeping the bar outside
// the screens is what makes it constant: a destination does not lose it by
// opening something, and the screen above it keeps every DIP left over.
//
// The frame is also where the page's own gray comes from: the reference draws
// every screen on #F5F5F5 and stands its cards on that, so the window's white
// is the wrong face under them (theme.go).
func (a *app) tabView(c *ui.Context) {
	k := a.phoneTokens(c)
	wide := a.wide(c)
	showNavigation := wide || a.screen != screenTranscript
	ui.Column(c).Fill().Background(k.Page).Children(func() {
		// Keep the destination content in its own flex item. Without this
		// boundary a large-text list can make its scroll child consume the
		// whole column, placing the fixed navigation bar after the window.
		a.notificationBanner(c, k)
		content := ui.Column(c).FillWidth().Grow(1).Basis(0).MinWidth(0).MinHeight(0)
		content.Children(func() {
			switch {
			case (a.screen == screenSessions || a.screen == screenTranscript) && wide:
				// The two conversation screens share one wide shape: on a
				// landscape phone or a tablet the list stays beside the
				// conversation instead of being replaced by it.
				a.panesView(c)
			case a.screen == screenSessions:
				showNavigation = !a.sessionsView(c)
			case a.screen == screenTranscript && a.drafting:
				a.draftPane(c, k, true)
			case a.screen == screenTranscript:
				a.transcriptView(c)
			case a.screen == screenFiles:
				a.filesView(c)
			default:
				a.settingsView(c)
			}
		})
		if showNavigation {
			a.navBar(c, k)
		}
	})
	a.conversationSearchSheet(c, k)
	a.phoneSheet(c, k)
	a.sessionWorkspaceSheet(c, k)
	a.conversationSheet(c, k)
	a.conversationActionSheet(c, k)
	a.notificationQuestionSheet(c, k)
	a.replySourceSheet(c, k)
	a.loopbackPreviewSheet(c, k)
	a.hostFileSheet(c, k)
	a.newProjectSheet(c, k)
}

// navBar is the phone's three destinations: conversations, files, settings.
// There is no fourth one for subagents or bots: the phone is a remote client,
// and a subagent belongs to the conversation on the host rather than to the
// person holding the phone (AGENTS.md §3).
func (a *app) navBar(c *ui.Context, k tokens) {
	bottomNav(c, k, []navItem{
		{Key: "conversations", Label: a.t("Conversations"), Glyph: icon("conversations")},
		{Key: "files", Label: a.t("Files"), Glyph: icon("folder")},
		{Key: "settings", Label: a.t("My settings"), Glyph: icon("settings")},
	}, a.tab(), a.chooseTab)
}

// connectionCard is where the host and this phone's pairing are set: the host's
// address, the pairing code and the two actions that follow from them. It is one
// card because they are one decision; a card for each would put the button a
// scroll away from the field it submits.
func (a *app) connectionCard(c *ui.Context, k tokens) {
	clipboard := c.Services()
	card(c, k, func() {
		var progress statusIndicator
		if a.busy {
			progress = statusIndicator{a.t("Connecting…"), statusPending}
		}
		cardRow(c.Key("pairing-connection"), k, cardRowOptions{Glyph: icon("laptop"), Label: a.t("Connect to another device"), Status: progress})
		if a.inviteName != "" && strings.TrimSpace(a.host) == a.inviteAddress {
			cardNote(c, k, a.inviteName, k.Muted)
		}
		cardDivider(c, k)
		if a.scanPairingCode != nil {
			cardRow(c.Key("scan-pairing-code"), k, cardRowOptions{
				Label: a.t("Scan pairing QR code"), Disabled: a.busy || a.scanningPairingCode,
				OnClick: a.scanInvitation,
			})
			cardDivider(c, k)
		}
		cardRow(c.Key("paste-pairing-link"), k, cardRowOptions{
			Label: a.t("Paste pairing link"), Disabled: a.busy || a.scanningPairingCode,
			OnClick: func() { a.prefillPairingLink(clipboard.ReadClipboard()) },
		})
		cardDivider(c, k)
		cardField(c, k, a.t("Device address"),
			a.t("Scan or paste an invitation to fill in the device address."),
			&a.host, "")
		cardDivider(c, k)
		cardField(c, k, a.t("Pairing code"),
			a.t("Use the pairing code from the device you want to connect to."),
			&a.code, "")
		cardDivider(c, k)
		if target, err := parseTarget(a.host); err == nil && target.relay {
			cardPassword(c.Key("relay-password"), k, a.t("Relay password (optional)"), &a.relayPassword)
			cardDivider(c, k)
		}
		ui.Column(c).Padding(k.Gap, 0, k.Gap, 0).Children(func() {
			primaryRow(c, k, actionOptions{Label: a.t("Connect"), Glyph: icon("remote-server"), Disabled: a.busy || a.scanningPairingCode, OnClick: a.connect})
		})
		if a.phone.pairingNotice != "" {
			cardError(c.Key("pairing-error"), k, a.phone.pairingNotice)
		}
	})
}

// languageCard switches the interface language in place. The phone reads the
// system language at start (main.go), but a reader whose phone is English and
// who wants the host's own wording — or the reverse — has no way to change the
// system setting without root. The two names are each language's own, so the
// choice reads the same whichever one is showing.
func (a *app) languageCard(c *ui.Context, k tokens) {
	card(c, k, func() {
		for i, choice := range []struct{ language, name string }{
			{"", a.t("Follow system")},
			{i18n.Chinese, "简体中文"},
			{i18n.English, "English"},
		} {
			choice := choice
			if i > 0 {
				cardDivider(c, k)
			}
			cardRow(c, k, cardRowOptions{
				Label: choice.name, Radio: true, Chosen: a.phone.locale == choice.language,
				OnClick: func() { a.setLanguage(choice.language) },
			})
		}
	})
}

// aboutCard is what this build is and the way to its one measurement screen:
// the one question a phone in a bug report has to answer without a shell, and
// the sub-screen that measures the client's own frames.
func (a *app) aboutCard(c *ui.Context, k tokens) {
	card(c, k, func() {
		a.panelRow(c, k, "info-circle", a.t("About this app"), "", panelAbout)
		cardDivider(c, k)
		cardRow(c, k, cardRowOptions{Glyph: icon("tag"), Label: a.t("Current version"), Value: appVersion()})
	})
}

// setLanguage shows the interface in one language and keeps the screen. The
// choice outlives the run: MyGo keeps the tag and reports it from ChosenLocale
// on the next start, which is the value startupLanguage reads — without this a
// phone switched to Chinese came back in English on every start, because the
// only choice MyGo remembered was an older build's (after.md §5).
func (a *app) setLanguage(language string) {
	a.phone.locale = language
	if language == "" {
		mygo.App.SetLocale("")
	} else {
		a.language = language
		mygo.App.SetLocale(i18n.Native(language))
	}
	a.repaint()
}

func (a *app) filesView(c *ui.Context) {
	k := a.phoneTokens(c)
	if t := a.fileTerminal; t != nil && t.visible {
		a.fileTerminalView(c, k, t)
		return
	}
	bar := barOptions{Center: func() { a.deviceCenter(c, k, a.t("Files")) }}
	if a.fileProjectID != "" && a.filePreview.path == "" && a.files.loaded {
		bar.Trailing = func() {
			barIcon(c.Key("files-terminal"), k, "terminal", a.t("Open terminal"), false, a.openFileTerminal)
		}
	}
	if a.fileProjectID != "" {
		bar.Leading = func() { barIcon(c.Key("files-up"), k, "alt-arrow-left", a.t("Up"), false, a.upFiles) }
	}
	phoneBar(c, k, bar)
	if a.fileProjectID == "" {
		a.fileProjects(c, k)
		return
	}
	if a.filePreview.path != "" {
		a.previewView(c, k, "project-preview", a.filePreview, a.refreshFiles, func() {
			a.downloadWorkspaceFile(&a.filePreview, a.fileProjectID, "", a.runProjectFile)
		})
		return
	}
	a.directoryView(c, k, directoryViewOptions{
		id: "file-entries:" + a.fileProjectID, path: a.fileDir, label: a.directoryLabel(),
		loadingLabel: a.t("Loading project files…"), listing: a.files,
		refresh: a.refreshFiles, openDir: a.openFileDir, openFile: a.openProjectFile,
	})
}

type directoryViewOptions struct {
	id, path, label, loadingLabel string
	listing                       filesState
	refresh                       func()
	openDir, openFile             func(string)
}

func (a *app) directoryView(c *ui.Context, k tokens, o directoryViewOptions) {
	switch {
	case o.listing.loading:
		emptyState(c, k, emptyOptions{Glyph: icon("folder"), Heading: o.loadingLabel})
		return
	case o.listing.problem != "":
		emptyState(c, k, emptyOptions{
			Glyph: icon("danger-triangle"), Heading: o.listing.problem,
			Action: &actionOptions{Label: a.t("Refresh"), OnClick: o.refresh},
		})
		return
	}
	entries := fileEntries(o.listing.files, o.path)
	filePathHeading(c, k, o.label)
	if len(entries) == 0 {
		emptyState(c, k, emptyOptions{Glyph: icon("folder"), Heading: a.t("This directory is empty.")})
		return
	}
	ui.Scroll(c.Key(o.id + ":" + o.path)).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			for i, entry := range entries {
				onClick := func() { o.openFile(entry.Path) }
				if entry.Dir {
					onClick = func() { o.openDir(entry.Path) }
				}
				fileRow(c.Key(entry.Path), k, fileRowOptions{
					Name: entry.Name, Directory: entry.Dir, Separator: i < len(entries)-1, OnClick: onClick,
				})
			}
			if o.listing.truncated {
				ui.Text(c, a.t("Some entries were omitted by the host.")).FontSize(k.Body).TextColor(k.Muted).Padding(k.PagePadding)
			}
		})
	})
}

func (a *app) fileProjects(c *ui.Context, k tokens) {
	projects := a.link.fileProjects()
	if len(projects) == 0 {
		if a.link.connected() {
			emptyState(c, k, emptyOptions{Glyph: icon("folder"), Heading: a.t("No project folders")})
		} else {
			ui.Column(c).Fill()
		}
		return
	}
	ui.Scroll(c.Key("file-projects")).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			for i, project := range projects {
				fileRow(c.Key(project.ID), k, fileRowOptions{
					Name: project.Name, Subtitle: project.Path, Directory: true, Project: true, Separator: i < len(projects)-1,
					OnClick: func() { a.openFileProject(project.ID) },
				})
			}
		})
	})
}

func (a *app) previewView(c *ui.Context, k tokens, key string, preview filePreviewState, refresh, download func()) {
	filePathHeading(c, k, preview.path)
	if !preview.loading {
		label := a.t("Download")
		if preview.downloading {
			label = a.t("Downloading…")
		}
		cardRow(c.Key(key+":download"), k, cardRowOptions{Label: label, Disabled: preview.downloading, OnClick: download})
	}
	if preview.downloadProblem != "" {
		filePathHeading(c, k, preview.downloadProblem)
	}
	switch {
	case preview.loading:
		emptyState(c, k, emptyOptions{Glyph: icon("document"), Heading: a.t("Loading file…")})
	case preview.problem != "":
		emptyState(c, k, emptyOptions{
			Glyph: icon("danger-triangle"), Heading: preview.problem,
			Action: &actionOptions{Label: a.t("Refresh"), OnClick: refresh},
		})
	case preview.unavailable:
		emptyState(c, k, emptyOptions{Glyph: icon("document"), Heading: a.t("Download this file to open it.")})
	case preview.content == "":
		emptyState(c, k, emptyOptions{Glyph: icon("document"), Heading: a.t("This file is empty.")})
	default:
		ui.Scroll(c.Key(key + ":" + preview.path)).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
			ui.Text(c, preview.content).FillWidth().FontSize(k.Body).Padding(k.PagePadding)
		})
	}
}

func filePathHeading(c *ui.Context, k tokens, path string) {
	ui.Text(c, path).FillWidth().FontSize(k.Body).TextColor(k.Muted).
		SingleLine().TruncateStart().PaddingX(k.PagePadding).PaddingY(k.GapMid)
}

func (a *app) directoryLabel() string {
	if a.fileDir != "" {
		return a.fileDir
	}
	if a.files.root != "" {
		return a.files.root
	}
	return a.t("Working directory")
}

// sessionsView returns whether the narrow view opened a project detail.
func (a *app) sessionsView(c *ui.Context) bool {
	k := a.phoneTokens(c)
	if a.projectID != "" {
		if project, found := a.selectedProject(); found {
			a.projectHeader(c, k, project)
			a.projectSessions(c, k, project, false)
			return true
		}
	}
	phoneBar(c, k, a.conversationBar(c, k))
	a.sessionList(c, k, false)
	return false
}

func (a *app) selectedProject() (projectRow, bool) {
	for _, project := range a.link.projects() {
		if project.ID == a.projectID {
			return project, true
		}
	}
	return projectRow{}, false
}

func (a *app) projectHeader(c *ui.Context, k tokens, project projectRow) {
	title := fmt.Sprintf("%s (%d)", a.projectName(project), len(project.Sessions))
	ui.Row(c).FillWidth().MinHeight(k.ChatHeaderHeight).Shrink(0).
		PaddingX(k.BarEdgeInset).Gap(k.GapSmall).AlignItems(ui.Center).Children(func() {
		barIcon(c.Key("project-back"), k, "alt-arrow-left", a.t("Back"), false, a.closeProject)
		ui.Box(c).Width(k.TapTarget).Shrink(0)
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(k.Title).FontWeight(600).MaxLines(1).Role(ui.RoleHeading).Level(1)
			if device := a.deviceLabel(); device != "" {
				ui.Text(c, device).FontSize(k.Caption).TextColor(k.Muted).MaxLines(1)
			}
		})
		feedbackSlot(c.Key("project-feedback"), k, a.notice)
		a.projectActions(c, k, project)
	})
}

func (a *app) conversationBar(c *ui.Context, k tokens) barOptions {
	var options barOptions
	if a.projectID != "" {
		options.Leading = func() {
			barIcon(c.Key("project-back"), k, "alt-arrow-left", a.t("Back"), false, a.closeProject)
		}
	} else if a.link.canSearchConversations() {
		options.Leading = func() { a.conversationSearchButton(c, k) }
	}
	if a.link.connected() || a.scanPairingCode != nil {
		options.Trailing = func() {
			barIconMenu(c.Key("home-new-menu"), k, "add-circle", a.t("New"), a.busy, func(menu *ui.Menu) {
				creationDisabled := a.busy || !a.link.connected()
				if menu.Item(a.t("New conversation")).ID("new-conversation").Disabled(creationDisabled).Chosen() {
					a.create()
				}
				if menu.Item(a.t("New project")).ID("new-project").Disabled(creationDisabled).Chosen() {
					a.openNewProject()
				}
				if project, found := a.selectedProject(); found {
					a.markProjectReadMenuItem(menu, project, creationDisabled)
				}
				if a.scanPairingCode != nil && menu.Item(a.t("Scan pairing QR code")).ID("scan-pairing-code").
					Disabled(a.busy || a.scanningPairingCode).Chosen() {
					a.startPairing()
					a.scanInvitation()
				}
			})
		}
	}
	return options
}

func (a *app) sessionList(c *ui.Context, k tokens, markOpen bool) {
	if a.deviceLabel() == "" && !a.link.connected() && len(a.link.projects()) == 0 {
		emptyState(c, k, emptyOptions{
			Pairing: true, Heading: a.t("No paired computer"),
			Detail: a.t("Pair GCode on a computer to view and control its conversations from this phone."),
			Action: &actionOptions{Label: a.t("Connect to another device"), Glyph: icon("pairing"), OnClick: a.startPairing},
		})
		return
	}

	if a.projectID != "" {
		if project, found := a.selectedProject(); found {
			a.projectSessions(c, k, project, markOpen)
			return
		}
	}

	a.homeList(c, k, markOpen)
}

func (a *app) projectName(project projectRow) string {
	if project.ID == unassignedProjectID {
		return a.t("Conversations")
	}
	return project.Name
}

func (a *app) projectSessions(c *ui.Context, k tokens, project projectRow, markOpen bool) {
	if markOpen {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, a.projectName(project)).FontSize(k.Title).Bold().PaddingX(k.PagePadding).PaddingY(k.GapMid)
			feedbackSlot(c.Key("wide-project-feedback"), k, a.notice)
		})
	}
	rows := projectSessionRows(project, a.projectQuery)
	if len(rows) == 0 {
		state := emptyOptions{Glyph: icon("chat-round-line"), Heading: a.t("No conversations yet")}
		if len(project.Sessions) > 0 {
			state.Heading = a.t("No matching conversations")
			state.Action = &actionOptions{Label: a.t("Clear search"), OnClick: func() { a.projectQuery = "" }}
		}
		emptyState(c, k, state)
		return
	}
	ui.Scroll(c.Key("project-conversations:" + project.ID)).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			for i, row := range rows {
				conversationRow(c.Key(row.ID), k, rowOptions{
					Title: row.Title, Subtitle: row.Preview, Time: a.activityTime(row.Updated),
					StatusReading: a.t(row.StatusLabel), UnreadReading: a.t("Unread"),
					Status: row.StatusLabel, Online: a.link.connected(), Unread: row.Unread,
					Separator: i < len(rows)-1, Selected: markOpen && row.ID == a.openSession,
					OnClick: func() { a.open(row.ID) },
				})
			}
		})
	})
}

// panesView is the wide shape of the two conversation screens: the list on the
// left and the open conversation on the right, so opening a conversation no
// longer hides the others. The bar names the open conversation; there is no
// "Back", because the list never went away.
func (a *app) panesView(c *ui.Context) {
	k := a.phoneTokens(c)
	phoneBar(c, k, a.conversationBar(c, k))
	ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
		// The seam is the list's own right border: the column keeps ListWidth
		// edge to edge and the conversation gets exactly the rest, which
		// never gets narrower than a portrait phone (tokens.go).
		ui.Column(c).Width(k.ListWidth).Shrink(0).BorderWidth(0, k.Hairline, 0, 0).BorderColor(k.Border).Children(func() {
			a.sessionList(c, k, true)
		})
		pane := ui.Column(c).Grow(1).Basis(0)
		if a.openSession != "" || a.drafting {
			pane.Background(k.ConversationPage)
		}
		pane.Children(func() {
			if a.drafting {
				a.draftPane(c, k, false)
				return
			}
			if a.openSession == "" {
				a.emptyConversation(c, k)
				return
			}
			a.conversationHeader(c, k, false)
			a.transcriptPane(c, k)
		})
	})
}

// emptyConversation is the right-hand pane before a conversation is chosen:
// the list stays usable, and the pane says what it wants instead of showing an
// empty transcript under a bar that names nothing.
func (a *app) emptyConversation(c *ui.Context, k tokens) {
	emptyState(c, k, emptyOptions{
		Glyph:   icon("chat-round-line"),
		Heading: a.t("No conversation open"),
		Detail:  a.t("Choose a conversation on the left; the phone only shows what the host sends."),
		Note:    a.notice,
	})
}

func (a *app) activityTime(when time.Time) string {
	if when.IsZero() {
		return ""
	}
	local := when.Local()
	now := time.Now()
	if local.Year() == now.Year() && local.YearDay() == now.YearDay() {
		return local.Format("15:04")
	}
	if a.language == i18n.Chinese {
		return local.Format("1月2日")
	}
	return local.Format("Jan 2")
}

func (a *app) transcriptView(c *ui.Context) {
	k := a.phoneTokens(c)
	ui.Column(c).Fill().Background(k.ConversationPage).Children(func() {
		a.conversationHeader(c, k, true)
		a.transcriptPane(c, k)
	})
}

// transcriptPane is the open conversation: its messages, the notice, the status
// lines and the composer. The narrow screen gives it the window under the top
// bar; the wide layout gives it the right-hand column beside the list.
//
// The composer is pinned to the bottom of the pane rather than being the last
// block of the scroll: as a scroll block it stood below the whole conversation,
// so a long one opened with the field off screen and the reader had to scroll to
// type (survey.md §1, 要点 2). The queue and the background tasks sit directly
// above it for the same reason: they belong to the turn that is running, not to
// the history that scrolls away.
func (a *app) transcriptPane(c *ui.Context, k tokens) {
	position := a.conversationNavigation(a.openSession)
	var swipe int
	ui.Column(c).Fill().Clip().Children(func() {
		finding := a.conversationFindOpen()
		if finding {
			a.conversationFindBar(c, k)
		}
		rows, status, history := a.link.transcriptViewState(a.openSession, a.compactMode, a.language)
		if finding && a.compactMode {
			a.find.revealCompactMatch(rows)
		}
		swipe = a.transcriptHistoryView(c, k, position, rows, status, history)
		if a.childConversationFooter(c, k) {
			return
		}
		// 排队与后台任务不属于历史：滚动历史时它们留在原处，就在输入框上方。
		ui.Column(c).FillWidth().Shrink(0).PaddingX(k.PagePadding).Gap(k.GapSmall).Children(func() {
			a.waitingLines(c, k, status)
		})
		if !a.pendingQuestionEntry(c, k) {
			a.conversationComposer(c, k, position, status)
		}
	})
	if swipe != 0 && a.stepConversation(swipe) {
		c.AnimationFrame()
	}
}

// waitingLines are the two bars that sit above the composer: what is queued
// behind the running turn and what is running in the background. Neither is
// history, so neither scrolls with it.
func (a *app) waitingLines(c *ui.Context, k tokens, status conversationStatus) {
	a.conversationQueue(c, k, status)
	if len(status.Background) > 0 {
		line := a.t("%d background tasks", len(status.Background))
		ui.Text(c, line).FontSize(k.Caption).TextColor(k.Muted).Label(line)
	}
}

func joinReading(parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, ", ")
}

// stepRow draws one step of work the way the phone shows every step: the action
// word and the object it touched on one line, what the step ended in on the
// second, and the body shut until the row is tapped.
//
// A file row keeps only the file's own name on the line and gives the whole path
// to assistive technology: at 360 DIP a path takes the room the name needs, and
// the name is what a person recognises (survey.md §4b).
func (a *app) stepRow(c *ui.Context, k tokens, step transcript.Row, rail stepRail) {
	label := ""
	if step.Label != "" {
		label = a.t(step.Label)
	}
	detail, spoken := step.Detail, step.Detail
	if step.File {
		detail = transcript.Basename(step.Detail)
	}
	var diff string
	if step.Change != nil {
		diff = fmt.Sprintf("+%d -%d", step.Change.Additions, step.Change.Deletions)
	}
	meta := a.stepMeta(step)
	accessible := label
	var resultGlyph *ui.SVG
	switch {
	case step.Status == transcript.StatusInterrupted:
		resultGlyph = icon("stop")
		accessible = joinReading(accessible, a.t("Interrupted"))
	case step.Kind == transcript.KindSubagent && step.Status == transcript.StatusDone:
		resultGlyph = icon("check")
		accessible = joinReading(accessible, a.t("Completed"))
	case step.Status == transcript.StatusFailed:
		resultGlyph = icon("danger-triangle")
		accessible = joinReading(accessible, a.t("Failed"))
	}
	if spoken != "" {
		if accessible != "" {
			accessible += ": "
		}
		accessible += spoken
	}
	accessible = joinReading(accessible, diff, meta)
	var motion stepMotion
	if step.Status == transcript.StatusRunning {
		accessible = joinReading(accessible, a.t("Running"))
		motion = stepMotionPending
		if step.Kind == transcript.KindTool {
			switch step.Glyph {
			case "terminal":
				motion = stepMotionTerminal
			case "pen":
				motion = stepMotionWriting
			}
		}
	}
	stepRow(c.Key("step:"+step.ID), k, stepOptions{
		Label: label, Detail: detail, DetailSuffix: diff, Meta: meta,
		Failed: step.Status == transcript.StatusFailed,
		Body:   step.Body, Accessible: accessible,
		Rail: rail, Glyph: icon(step.Glyph), ResultGlyph: resultGlyph, Motion: motion,
	})
}

// stepMeta keeps status and result details below the tool's title.
func (a *app) stepMeta(step transcript.Row) string {
	parts := make([]string, 0, 4)
	if step.ExitCode != nil {
		parts = append(parts, a.t("Exit code: %d", *step.ExitCode))
	}
	if step.HookEvent != "" {
		parts = append(parts, step.HookEvent)
	}
	return strings.Join(parts, ", ")
}

// copyFeedback is how long a message's copy entry shows what the tap did.
const copyFeedback = 1500 * time.Millisecond

// copyState is what one message's copy entry says just after a tap: the label
// it shows in place of "Copy", and until when.
type replyCopyState struct {
	open   bool
	result string
	fresh  bool
	until  time.Time
}

func (a *app) replyCopyFeedback(c *ui.Context, k tokens, state *replyCopyState, mine bool) {
	if state.fresh {
		state.fresh = false
		state.until = c.Now().Add(copyFeedback)
		c.Announce(a.t(state.result))
	}
	if state.result != "" {
		if c.Now().Before(state.until) {
			messageCopyFeedback(c, k, a.t(state.result), state.result != "Copied", mine)
			c.After(state.until.Sub(c.Now()))
		} else {
			state.result = ""
		}
	}
}

func (state *replyCopyState) write(c *ui.Context, body string) {
	c.WriteClipboardThen(body, func(err error) {
		state.result = "Copied"
		if err != nil {
			state.result = "Copy failed. Try again."
		}
		state.fresh = true
	})
}

// milliseconds states a sub-second budget without rounding it to "0s".
func milliseconds(d time.Duration) string {
	return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
}

func (a *app) paintGate(c *ui.Context) {
	k := a.phoneTokens(c)
	// The gate is a sub-screen, not a destination: it has no navigation under
	// it, but it still stands on the page's own gray. A white body under the
	// gray bar would be the one screen with a seam the reference does not
	// have (theme.go).
	ui.Column(c).Fill().Background(k.Page).Children(func() {
		phoneBar(c, k, barOptions{
			Title: a.t("Frame gate"),
			Leading: func() {
				barEntry(c, k, barEntryOptions{Label: a.t("Back"), OnClick: func() {
					// The frame gate is entered from Settings; going back
					// returns there, not to the conversation list.
					a.screen = screenSettings
					a.repaint()
				}})
			},
		})
		ui.Scroll(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
			ui.Column(c).Padding(k.PagePadding).Gap(k.Gap).Children(func() {
				// The budget is a fraction of a frame, so it is stated in milliseconds:
				// the whole-second duration format would round it to zero and say nothing.
				ui.Text(c, a.t("One frame is %s at %d Hz. This client's own work on a frame must stay under %s, a quarter of it.",
					milliseconds(mobilegate.FrameBudget), mobilegate.RefreshHz,
					milliseconds(mobilegate.WorkBudget))).FontSize(k.Body).TextColor(k.Muted)
				ui.Text(c, a.t("The run folds one streamed delta per frame and projects %d messages, which is what a screen costs while a turn streams.", gateMessages)).FontSize(k.Body).TextColor(k.Muted)
				label := a.t("Start a %s run", i18n.Duration(a.language, gateDuration.Milliseconds()))
				if a.gate.running {
					label = a.t("Running…")
				}
				actionButton(c, k, actionOptions{Label: label, Primary: true, Disabled: a.gate.running, OnClick: a.startGate})
				ui.Text(c, a.t("Frames measured: %d", a.gate.stats.Count())).FontSize(k.Body)
				if !a.gate.running {
					// Percentiles sort the collected samples. Report them after
					// the run so the diagnostic UI does not add work to each frame.
					ui.Text(c, a.t("p50 %s", milliseconds(a.gate.stats.Percentile(0.5)))).FontSize(k.Body)
					ui.Text(c, a.t("p99 %s", milliseconds(a.gate.stats.Percentile(0.99)))).FontSize(k.Body)
					ui.Text(c, a.t("Screens built: %d, p99 %s", a.frames.Count(), milliseconds(a.frames.Percentile(0.99)))).FontSize(k.Body)
					if ok, worst := a.gate.stats.Verdict(); a.gate.stats.Count() > 0 {
						verdict := a.t("Over budget")
						if ok {
							verdict = a.t("Within budget")
						}
						ui.Text(c, a.t("%s: p99 %s against %s", verdict, roundMicro(worst), milliseconds(mobilegate.WorkBudget))).FontSize(k.Body)
					}
				}
				ui.Text(c, a.t("This is the Go side only. Display frame times and dropped frames need a device: run scripts/mobile-frame-gate and record its report.")).FontSize(k.Caption).TextColor(k.Muted)
				if a.notice != "" {
					// The notice is already phrased for the reader: describe (failure.go)
					// translated it where the failure was caught.
					ui.Text(c, a.notice).FontSize(k.Caption).TextColor(k.Muted)
				}
			})
		})
	})
}
