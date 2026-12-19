package main

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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
func (a *app) tabView() {
	k := a.phoneTokens()
	wide := a.wide()
	showNavigation := wide || a.screen != screenTranscript
	// TODO(mygo 1.0): .Background(k.Page) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(k.Page)).Children(func() {
		// Keep the destination content in its own flex item. Without this
		// boundary a large-text list can make its scroll child consume the
		// whole column, placing the fixed navigation bar after the window.
		a.notificationBanner(k)
		content := ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0))
		content.Children(func() {
			switch {
			case (a.screen == screenSessions || a.screen == screenTranscript) && wide:
				// The two conversation screens share one wide shape: on a
				// landscape phone or a tablet the list stays beside the
				// conversation instead of being replaced by it.
				a.panesView()
			case a.screen == screenSessions:
				showNavigation = !a.sessionsView()
			case a.screen == screenTranscript && a.drafting:
				a.draftPane(k, true)
			case a.screen == screenTranscript:
				a.transcriptView()
			case a.screen == screenFiles:
				a.filesView()
			default:
				a.settingsView()
			}
		})
		if showNavigation {
			a.navBar(k)
		}
	})
	a.conversationSearchSheet(k)
	a.phoneSheet(k)
	a.sessionWorkspaceSheet(k)
	a.conversationSheet(k)
	a.conversationActionSheet(k)
	a.notificationQuestionSheet(k)
	a.replySourceSheet(k)
	a.loopbackPreviewSheet(k)
	a.hostFileSheet(k)
	a.newProjectSheet(k)
}

// navBar is the phone's three destinations: conversations, files, settings.
// There is no fourth one for subagents or bots: the phone is a remote client,
// and a subagent belongs to the conversation on the host rather than to the
// person holding the phone (AGENTS.md §3).
func (a *app) navBar(k tokens) {
	bottomNav(k, []navItem{
		{Key: "conversations", Label: a.t("Conversations"), Glyph: icon("conversations")},
		{Key: "files", Label: a.t("Files"), Glyph: icon("folder")},
		{Key: "settings", Label: a.t("My settings"), Glyph: icon("settings")},
	}, a.tab(), a.chooseTab)
}

// connectionCard is where the host and this phone's pairing are set: the host's
// address, the pairing code and the two actions that follow from them. It is one
// card because they are one decision; a card for each would put the button a
// scroll away from the field it submits.
func (a *app) connectionCard(k tokens) {
	ui.DynamicOn(a.pairingUpdates().Get, func(uint64) { a.pairingForm(k) })
}

func (a *app) pairingForm(k tokens) {
	c := ui.Current()
	host := ui.NewSignal(a.host)
	card(k, func() {
		var progress statusIndicator
		if a.busy {
			progress = statusIndicator{a.t("Connecting…"), statusPending}
		}
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{Glyph: icon("laptop"), Label: a.t("Connect to another device"), Status: progress})
		ui.Show(func() bool { return a.inviteName != "" && strings.TrimSpace(host.Get()) == a.inviteAddress }, func() {
			cardNote(k, a.inviteName, k.Muted)
		})
		cardDivider(k)
		if a.scanPairingCode != nil {
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{
				Label: a.t("Scan pairing QR code"), Disabled: a.busy || a.scanningPairingCode,
				OnClick: a.scanInvitation,
			})
			cardDivider(k)
		}
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{
			Label: a.t("Paste pairing link"), Disabled: a.busy || a.scanningPairingCode,
			OnClick: func() { a.prefillPairingLink(c.Clipboard().Text()) },
		})
		cardDivider(k)
		cardFieldSignal(k, a.t("Device address"),
			a.t("Scan or paste an invitation to fill in the device address."),
			host, "", false, func() { a.host = host.Peek() })
		cardDivider(k)
		cardField(k, a.t("Pairing code"),
			a.t("Use the pairing code from the device you want to connect to."),
			&a.code, "")
		cardDivider(k)
		ui.Show(func() bool {
			target, err := parseTarget(host.Get())
			return err == nil && target.relay
		}, func() {
			// TODO(mygo 1.0): cardPassword no longer takes a context: give the key to the element it makes with .Key
			cardPassword(k, a.t("Relay password (optional)"), &a.relayPassword)
			cardDivider(k)
		})
		// TODO(mygo 1.0): .Padding(k.Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Padding(k.Gap, 0, k.Gap, 0)).Children(func() {
			primaryRow(k, actionOptions{Label: a.t("Connect"), Glyph: icon("remote-server"), Disabled: a.busy || a.scanningPairingCode, OnClick: a.connect})
		})
		if a.phone.pairingNotice != "" {
			// TODO(mygo 1.0): cardError no longer takes a context: give the key to the element it makes with .Key
			cardError(k, a.phone.pairingNotice)
		}
	})
}

// languageCard switches the interface language in place. The phone reads the
// system language at start (main.go), but a reader whose phone is English and
// who wants the host's own wording — or the reverse — has no way to change the
// system setting without root. The two names are each language's own, so the
// choice reads the same whichever one is showing.
func (a *app) languageCard(k tokens) {
	card(k, func() {
		for i, choice := range []struct{ language, name string }{
			{"", a.t("Follow system")},
			{i18n.Chinese, "简体中文"},
			{i18n.English, "English"},
		} {
			choice := choice
			if i > 0 {
				cardDivider(k)
			}
			cardRow(k, cardRowOptions{
				Label: choice.name, Radio: true, Chosen: a.phone.locale == choice.language,
				OnClick: func() { a.setLanguage(choice.language) },
			})
		}
	})
}

// aboutCard is what this build is and the way to its one measurement screen:
// the one question a phone in a bug report has to answer without a shell, and
// the sub-screen that measures the client's own frames.
func (a *app) aboutCard(k tokens) {
	card(k, func() {
		a.panelRow(k, "info-circle", a.t("About this app"), "", panelAbout)
		cardDivider(k)
		cardRow(k, cardRowOptions{Glyph: icon("tag"), Label: a.t("Current version"), Value: appVersion()})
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

func (a *app) filesView() {
	k := a.phoneTokens()
	ui.Dynamic(func() { a.filesContent(k, a.fileScreenUpdates().Get()) })
}

func (a *app) filesContent(k tokens, view fileScreenState) {
	if t := view.terminal; t != nil {
		a.fileTerminalView(k, t)
		return
	}
	bar := barOptions{Center: func() { a.deviceCenter(k, a.t("Files")) }}
	if view.project != "" && view.preview.path == "" && view.listing.loaded {
		bar.Trailing = func() {
			// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
			barIcon(k, "terminal", a.t("Open terminal"), false, a.openFileTerminal)
		}
	}
	if view.project != "" {
		bar.Leading = func() {
			// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
			barIcon(k, "alt-arrow-left", a.t("Up"), false, a.upFiles)
		}
	}
	phoneBar(k, bar)
	if view.project == "" {
		ui.DynamicOn(a.hostRevision.Get, func(uint64) { a.fileProjects(k) })
		return
	}
	if view.preview.path != "" {
		a.previewView(k, "project-preview", view.preview, a.refreshFiles, func() {
			a.downloadWorkspaceFile(&a.filePreview, view.project, "", a.runProjectFile)
		})
		return
	}
	a.directoryView(k, directoryViewOptions{
		id: "file-entries:" + view.project, path: view.directory, label: a.directoryLabel(),
		loadingLabel: a.t("Loading project files…"), listing: view.listing,
		refresh: a.refreshFiles, openDir: a.openFileDir, openFile: a.openProjectFile,
	})
}

type directoryViewOptions struct {
	id, path, label, loadingLabel string
	listing                       filesState
	refresh                       func()
	openDir, openFile             func(string)
}

func (a *app) directoryView(k tokens, o directoryViewOptions) {
	switch {
	case o.listing.loading:
		emptyState(k, emptyOptions{Glyph: icon("folder"), Heading: o.loadingLabel})
		return
	case o.listing.problem != "":
		emptyState(k, emptyOptions{
			Glyph: icon("danger-triangle"), Heading: o.listing.problem,
			Action: &actionOptions{Label: a.t("Refresh"), OnClick: o.refresh},
		})
		return
	}
	entries := fileEntries(o.listing.files, o.path)
	filePathHeading(k, o.label)
	if len(entries) == 0 {
		emptyState(k, emptyOptions{Glyph: icon("folder"), Heading: a.t("This directory is empty.")})
		return
	}
	ui.ScrollView().Key(o.id+":"+o.path).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			for i, entry := range entries {
				onClick := func() { o.openFile(entry.Path) }
				if entry.Dir {
					onClick = func() { o.openDir(entry.Path) }
				}
				// TODO(mygo 1.0): fileRow no longer takes a context: give the key to the element it makes with .Key
				fileRow(k, fileRowOptions{
					Name: entry.Name, Directory: entry.Dir, Separator: i < len(entries)-1, OnClick: onClick,
				})
			}
			if o.listing.truncated {
				// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Padding(k.PagePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(a.t("Some entries were omitted by the host.")).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.Padding(k.PagePadding))
			}
		})
	})
}

func (a *app) fileProjects(k tokens) {
	projects := a.link.fileProjects()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(projects) == 0 {
		if a.link.connected() {
			emptyState(k, emptyOptions{Glyph: icon("folder"), Heading: a.t("No project folders")})
		} else {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill))
		}
		return
	}
	ui.ScrollView().Key("file-projects").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			for i, project := range projects {
				// TODO(mygo 1.0): fileRow no longer takes a context: give the key to the element it makes with .Key
				fileRow(k, fileRowOptions{
					Name: project.Name, Subtitle: project.Path, Directory: true, Project: true, Separator: i < len(projects)-1,
					OnClick: func() { a.openFileProject(project.ID) },
				})
			}
		})
	})
}

func (a *app) previewView(k tokens, key string, preview filePreviewState, refresh, download func()) {
	filePathHeading(k, preview.path)
	if !preview.loading {
		label := a.t("Download")
		if preview.downloading {
			label = a.t("Downloading…")
		}
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{Label: label, Disabled: preview.downloading, OnClick: download})
	}
	if preview.downloadProblem != "" {
		filePathHeading(k, preview.downloadProblem)
	}
	switch {
	case preview.loading:
		emptyState(k, emptyOptions{Glyph: icon("document"), Heading: a.t("Loading file…")})
	case preview.problem != "":
		emptyState(k, emptyOptions{
			Glyph: icon("danger-triangle"), Heading: preview.problem,
			Action: &actionOptions{Label: a.t("Refresh"), OnClick: refresh},
		})
	case preview.unavailable:
		emptyState(k, emptyOptions{Glyph: icon("document"), Heading: a.t("Download this file to open it.")})
	case preview.content == "":
		emptyState(k, emptyOptions{Glyph: icon("document"), Heading: a.t("This file is empty.")})
	default:
		ui.ScrollView().Key(key+":"+preview.path).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Padding(k.PagePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(preview.content).Style(s.Width(s.Fill), s.FontSize(k.Body), s.Padding(k.PagePadding))
		})
	}
}

func filePathHeading(k tokens, path string) {
	// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .PaddingX(k.PagePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .PaddingY(k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(path).Style(s.Width(s.Fill), s.FontSize(k.Body), s.TextColor(k.Muted), s.SingleLine(true), s.Padding(k.GapMid, k.PagePadding, k.GapMid, k.PagePadding)).TruncateStart()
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
func (a *app) sessionsView() bool {
	k := a.phoneTokens()
	if a.projectID != "" {
		if project, found := a.selectedProject(); found {
			a.projectHeader(k, project)
			a.projectSessions(k, project, false)
			return true
		}
	}
	phoneBar(k, a.conversationBar(k))
	a.sessionList(k, false)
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

func (a *app) projectHeader(k tokens, project projectRow) {
	title := fmt.Sprintf("%s (%d)", a.projectName(project), len(project.Sessions))
	// TODO(mygo 1.0): .MinHeight(k.ChatHeaderHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .PaddingX(k.BarEdgeInset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(k.ChatHeaderHeight), s.NoShrink(true), s.Padding(0, k.BarEdgeInset, 0, k.BarEdgeInset), s.Gap(k.GapSmall), s.Align(s.Center)).Children(func() {
		// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
		barIcon(k, "alt-arrow-left", a.t("Back"), false, a.closeProject)
		// TODO(mygo 1.0): .Width(k.TapTarget) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Width(k.TapTarget), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): .FontSize(k.Title) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(title).Style(s.FontSize(k.Title), s.FontWeight(600), s.MaxLines(1)).Role(ui.RoleHeading).Level(1)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if device := a.deviceLabel(); device != "" {
				// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(device).Style(s.FontSize(k.Caption), s.TextColor(k.Muted), s.MaxLines(1))
			}
		})
		// TODO(mygo 1.0): feedbackSlot no longer takes a context: give the key to the element it makes with .Key
		ui.DynamicOn(a.feedbackUpdates().Get, func(notice string) { feedbackSlot(k, notice) })
		a.projectActions(k, project)
	})
}

func (a *app) conversationBar(k tokens) barOptions {
	var options barOptions
	if a.projectID != "" {
		options.Leading = func() {
			// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
			barIcon(k, "alt-arrow-left", a.t("Back"), false, a.closeProject)
		}
	} else if a.link.canSearchConversations() {
		options.Leading = func() { a.conversationSearchButton(k) }
	}
	if a.link.connected() || a.scanPairingCode != nil {
		options.Trailing = func() {
			// TODO(mygo 1.0): barIconMenu no longer takes a context: give the key to the element it makes with .Key
			barIconMenu(k, "add-circle", a.t("New"), a.busy, func(menu *ui.Menu) {
				creationDisabled := a.busy || !a.link.connected()
				menu.Item(a.t("New conversation")).ID("new-conversation").Disabled(creationDisabled).OnClick(func() {
					a.create()
				})
				menu.Item(a.t("New project")).ID("new-project").Disabled(creationDisabled).OnClick(func() {
					a.openNewProject()
				})
				if project, found := a.selectedProject(); found {
					a.markProjectReadMenuItem(menu, project, creationDisabled)
				}
				if a.scanPairingCode != nil {
					menu.Item(a.t("Scan pairing QR code")).ID("scan-pairing-code").
						Disabled(a.busy || a.scanningPairingCode).OnClick(func() {
						a.startPairing()
						a.scanInvitation()
					})
				}
			})
		}
	}
	return options
}

func (a *app) sessionList(k tokens, markOpen bool) {
	type listState struct {
		projects  []projectRow
		connected bool
		device    string
	}
	state := ui.NewMemoFunc(func() listState {
		a.hostRevision.Get()
		return listState{a.link.projects(), a.link.connected(), a.deviceLabel()}
	}, func(previous, next listState) bool { return reflect.DeepEqual(previous, next) })
	ui.Dynamic(func() {
		current := state.Get()
		a.showSessionList(k, markOpen, current.device == "" && !current.connected && len(current.projects) == 0)
	})
}

func (a *app) showSessionList(k tokens, markOpen, unpaired bool) {
	if unpaired {
		emptyState(k, emptyOptions{
			Pairing: true, Heading: a.t("No paired computer"),
			Detail: a.t("Pair GCode on a computer to view and control its conversations from this phone."),
			Action: &actionOptions{Label: a.t("Connect to another device"), Glyph: icon("pairing"), OnClick: a.startPairing},
		})
		return
	}

	if a.projectID != "" {
		if project, found := a.selectedProject(); found {
			a.projectSessions(k, project, markOpen)
			return
		}
	}

	a.homeList(k, markOpen)
}

func (a *app) projectName(project projectRow) string {
	if project.ID == unassignedProjectID {
		return a.t("Conversations")
	}
	return project.Name
}

func (a *app) projectSessions(k tokens, project projectRow, markOpen bool) {
	if markOpen {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			// TODO(mygo 1.0): .FontSize(k.Title) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .PaddingX(k.PagePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .PaddingY(k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(a.projectName(project)).Style(s.FontSize(k.Title), s.FontWeight(s.Bold), s.Padding(k.GapMid, k.PagePadding, k.GapMid, k.PagePadding))
			// TODO(mygo 1.0): feedbackSlot no longer takes a context: give the key to the element it makes with .Key
			ui.DynamicOn(a.feedbackUpdates().Get, func(notice string) { feedbackSlot(k, notice) })
		})
	}
	ui.DynamicOn(a.projectQuery.Get, func(query string) {
		rows := projectSessionRows(project, query)
		if len(rows) == 0 {
			state := emptyOptions{Glyph: icon("chat-round-line"), Heading: a.t("No conversations yet")}
			if len(project.Sessions) > 0 {
				state.Heading = a.t("No matching conversations")
				state.Action = &actionOptions{Label: a.t("Clear search"), OnClick: func() { a.projectQuery.Set("") }}
			}
			emptyState(k, state)
			return
		}
		ui.ScrollView().Key("project-conversations:"+project.ID).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				for i, row := range rows {
					// TODO(mygo 1.0): conversationRow no longer takes a context: give the key to the element it makes with .Key
					conversationRow(k, rowOptions{
						Title: row.Title, Subtitle: row.Preview, Time: a.activityTime(row.Updated),
						StatusReading: a.t(row.StatusLabel), UnreadReading: a.t("Unread"),
						Status: row.StatusLabel, Online: a.link.connected(), Unread: row.Unread,
						Separator: i < len(rows)-1, Selected: markOpen && row.ID == a.openSession,
						OnClick: func() { a.open(row.ID) },
					})
				}
			})
		})
	})
}

// panesView is the wide shape of the two conversation screens: the list on the
// left and the open conversation on the right, so opening a conversation no
// longer hides the others. The bar names the open conversation; there is no
// "Back", because the list never went away.
func (a *app) panesView() {
	k := a.phoneTokens()
	phoneBar(k, a.conversationBar(k))
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).Children(func() {
		// The seam is the list's own right border: the column keeps ListWidth
		// edge to edge and the conversation gets exactly the rest, which
		// never gets narrower than a portrait phone (tokens.go).
		// TODO(mygo 1.0): .Width(k.ListWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .BorderWidth(k.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .BorderColor(k.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(k.ListWidth), s.NoShrink(true), s.BorderColor(k.Border), s.BorderWidth(0, k.Hairline, 0, 0)).Children(func() {
			a.sessionList(k, true)
		})
		pane := ui.Column().Style(s.Grow(1), s.Basis(0))
		if a.openSession != "" || a.drafting {
			pane.Style(s.Background(k.ConversationPage))
		}
		pane.Children(func() {
			if a.drafting {
				a.draftPane(k, false)
				return
			}
			if a.openSession == "" {
				a.emptyConversation(k)
				return
			}
			a.conversationHeader(k, false)
			a.transcriptPane(k)
		})
	})
}

// emptyConversation is the right-hand pane before a conversation is chosen:
// the list stays usable, and the pane says what it wants instead of showing an
// empty transcript under a bar that names nothing.
func (a *app) emptyConversation(k tokens) {
	emptyState(k, emptyOptions{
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

func (a *app) transcriptView() {
	k := a.phoneTokens()
	// TODO(mygo 1.0): .Background(k.ConversationPage) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(k.ConversationPage)).Children(func() {
		a.conversationHeader(k, true)
		a.transcriptPane(k)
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
func (a *app) transcriptPane(k tokens) {
	position := a.conversationNavigation(a.openSession)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip)).Children(func() {
		finding := a.conversationFindOpen()
		if finding {
			a.conversationFindBar(k)
		}
		_, status, _ := a.link.transcriptViewState(a.openSession, a.compactMode, a.language)
		a.transcriptHistoryView(k, position)
		if a.childConversationFooter(k) {
			return
		}
		// 排队与后台任务不属于历史：滚动历史时它们留在原处，就在输入框上方。
		// TODO(mygo 1.0): .PaddingX(k.PagePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(0, k.PagePadding, 0, k.PagePadding), s.Gap(k.GapSmall)).Children(func() {
			a.waitingLines(k, status)
		})
		if !a.pendingQuestionEntry(k) {
			a.conversationComposer(k, position, status)
		}
	})
}

// waitingLines are the two bars that sit above the composer: what is queued
// behind the running turn and what is running in the background. Neither is
// history, so neither scrolls with it.
func (a *app) waitingLines(k tokens, status conversationStatus) {
	a.conversationQueue(k, status)
	if len(status.Background) > 0 {
		line := a.t("%d background tasks", len(status.Background))
		// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(line).Style(s.FontSize(k.Caption), s.TextColor(k.Muted)).Label(line)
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
func (a *app) stepRow(k tokens, step transcript.Row, rail stepRail, start time.Time) {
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
	stepRow(k, stepOptions{
		Label: label, Detail: detail, DetailSuffix: diff, Meta: meta,
		Failed: step.Status == transcript.StatusFailed,
		Body:   step.Body, Accessible: accessible,
		Rail: rail, Glyph: icon(step.Glyph), ResultGlyph: resultGlyph, Motion: motion, Start: start,
	}).Key("step:" + step.ID)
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
	result       *ui.Signal[string]
	cancelExpiry func()
}

func (state *replyCopyState) resultSignal() *ui.Signal[string] {
	if state.result == nil {
		state.result = ui.NewSignal("")
	}
	return state.result
}

func (a *app) replyCopyFeedback(k tokens, state *replyCopyState, mine bool) {
	c := ui.Current()
	result := state.resultSignal()
	ui.Watch(result.Get, func(value, _ string) {
		if value != "" {
			c.Announce(a.t(value))
		}
	})
	ui.DynamicOn(result.Get, func(value string) {
		if value != "" {
			messageCopyFeedback(k, a.t(value), value != "Copied", mine)
		}
	})
}

func (state *replyCopyState) write(body string) {
	c := ui.Current()
	result := state.resultSignal()
	c.WriteClipboardThen(body, func(err error) {
		if state.cancelExpiry != nil {
			state.cancelExpiry()
		}
		if err != nil {
			result.Set("Copy failed. Try again.")
		} else {
			result.Set("Copied")
		}
		state.cancelExpiry = c.After(copyFeedback, func() {
			result.Set("")
			state.cancelExpiry = nil
		})
	})
}

// milliseconds states a sub-second budget without rounding it to "0s".
func milliseconds(d time.Duration) string {
	return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
}

func (a *app) paintGate() {
	k := a.phoneTokens()
	// The gate is a sub-screen, not a destination: it has no navigation under
	// it, but it still stands on the page's own gray. A white body under the
	// gray bar would be the one screen with a seam the reference does not
	// have (theme.go).
	// TODO(mygo 1.0): .Background(k.Page) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(k.Page)).Children(func() {
		phoneBar(k, barOptions{
			Title: a.t("Frame gate"),
			Leading: func() {
				barEntry(k, barEntryOptions{Label: a.t("Back"), OnClick: func() {
					// The frame gate is entered from Settings; going back
					// returns there, not to the conversation list.
					a.screen = screenSettings
					a.repaint()
				}})
			},
		})
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			// TODO(mygo 1.0): .Padding(k.PagePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(k.Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(s.Padding(k.PagePadding), s.Gap(k.Gap)).Children(func() {
				// The budget is a fraction of a frame, so it is stated in milliseconds:
				// the whole-second duration format would round it to zero and say nothing.
				// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(a.t("One frame is %s at %d Hz. This client's own work on a frame must stay under %s, a quarter of it.",
					milliseconds(mobilegate.FrameBudget), mobilegate.RefreshHz,
					milliseconds(mobilegate.WorkBudget))).Style(s.FontSize(k.Body), s.TextColor(k.Muted))
				// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(a.t("The run folds one streamed delta per frame and projects %d messages, which is what a screen costs while a turn streams.", gateMessages)).Style(s.FontSize(k.Body), s.TextColor(k.Muted))
				ui.DynamicOn(a.gate.running.Get, func(running bool) {
					label := a.t("Start a %s run", i18n.Duration(a.language, gateDuration.Milliseconds()))
					if running {
						label = a.t("Running…")
					}
					actionButton(k, actionOptions{Label: label, Primary: true, Disabled: running, OnClick: a.startGate})
				})
				ui.Text(func() string { return a.t("Frames measured: %d", a.gate.samples.Get()) }).Style(s.FontSize(k.Body))
				ui.Show(func() bool { return !a.gate.running.Get() }, func() {
					// Percentiles sort the collected samples. Report them after
					// the run so the diagnostic UI does not add work to each frame.
					// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(a.t("p50 %s", milliseconds(a.gate.stats.Percentile(0.5)))).Style(s.FontSize(k.Body))
					// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(a.t("p99 %s", milliseconds(a.gate.stats.Percentile(0.99)))).Style(s.FontSize(k.Body))
					// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(a.t("Screens built: %d, p99 %s", a.frames.Count(), milliseconds(a.frames.Percentile(0.99)))).Style(s.FontSize(k.Body))
					if ok, worst := a.gate.stats.Verdict(); a.gate.stats.Count() > 0 {
						verdict := a.t("Over budget")
						if ok {
							verdict = a.t("Within budget")
						}
						// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(a.t("%s: p99 %s against %s", verdict, roundMicro(worst), milliseconds(mobilegate.WorkBudget))).Style(s.FontSize(k.Body))
					}
				})
				// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(a.t("This is the Go side only. Display frame times and dropped frames need a device: run scripts/mobile-frame-gate and record its report.")).Style(s.FontSize(k.Caption), s.TextColor(k.Muted))
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if a.notice != "" {
					// The notice is already phrased for the reader: describe (failure.go)
					// translated it where the failure was caught.
					// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(a.notice).Style(s.FontSize(k.Caption), s.TextColor(k.Muted))
				}
			})
		})
	})
}
