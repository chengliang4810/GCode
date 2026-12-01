package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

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
	k := phoneTokens(c.Theme())
	ui.Column(c).Fill().Background(k.Page).Children(func() {
		switch {
		case (a.screen == screenSessions || a.screen == screenTranscript) && a.wide(c):
			// The two conversation screens share one wide shape: on a
			// landscape phone or a tablet the list stays beside the
			// conversation instead of being replaced by it.
			a.panesView(c)
		case a.screen == screenSessions:
			a.sessionsView(c)
		case a.screen == screenTranscript:
			a.transcriptView(c)
		case a.screen == screenFiles:
			a.filesView(c)
		default:
			a.settingsView(c)
		}
		a.navBar(c, k)
	})
}

// topBar is the phone's own top bar. It takes the page's face rather than the
// window's: the reference draws the bar and the page under it in the same gray,
// so a white bar over a #F5F5F5 screen would be a seam the reference does not
// have (theme.go).
func (a *app) topBar(c *ui.Context, k tokens, o mobile.TopBarOptions) ui.Element {
	page := k.Page
	o.Background = &page
	return mobile.TopBar(c, o)
}

// navBar is the phone's three destinations: conversations, files, settings.
// There is no fourth one for subagents or bots: the phone is a remote client,
// and a subagent belongs to the conversation on the host rather than to the
// person holding the phone (AGENTS.md §3).
func (a *app) navBar(c *ui.Context, k tokens) {
	bottomNav(c, k, []navItem{
		{Key: "conversations", Label: a.t("Conversations")},
		{Key: "files", Label: a.t("Files")},
		{Key: "settings", Label: a.t("Settings")},
	}, a.tab(), a.goTab)
}

// settingsView is the third destination: where the host is reached from, the
// interface language, the frame gate, and the version. The address fields live
// here rather than on a screen of their own because a phone that is not
// connected still has to reach them, and the destinations are the only
// navigation there is.
func (a *app) settingsView(c *ui.Context) {
	k := phoneTokens(c.Theme())
	a.topBar(c, k, mobile.TopBarOptions{Title: a.t("Settings")})
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Padding(k.PagePadding).Gap(k.Section).Children(func() {
			a.connectionSection(c, k)
			a.languageSection(c, k)
			a.frameGateSection(c, k)
			a.versionLine(c, k)
		})
	})
}

// connectionSection is where the host and this phone's pairing are set: the
// same words the connect screen used, in the settings page's own frame.
func (a *app) connectionSection(c *ui.Context, k tokens) {
	ui.Column(c).Gap(k.Gap).Children(func() {
		ui.Text(c, a.t("Connect to your host")).FontSize(k.Title).Bold()
		ui.Text(c, a.t("This app is a remote client. Conversations, runs and tools stay on the host; the phone only shows what the host sends.")).FontSize(k.Body).TextColor(k.Muted)
		ui.Text(c, a.t("Host address")).FontSize(k.Caption).TextColor(k.Muted)
		ui.TextInput(c, &a.host).Placeholder(a.t("wss://relay.example:27656#host-id"))
		ui.Text(c, a.t("Enter the relay address and the host id the host shows you. The relay forwards encrypted bytes: it cannot read your conversations.")).FontSize(k.Caption).TextColor(k.Muted)
		ui.Text(c, a.t("A direct https:// address is a debugging option. It needs the host to open a public port, which it no longer does by default.")).FontSize(k.Caption).TextColor(k.Muted)
		ui.Text(c, a.t("Pairing code")).FontSize(k.Caption).TextColor(k.Muted)
		ui.TextInput(c, &a.code).Placeholder(a.t("Only when this phone is new to the host"))
		ui.Text(c, a.t("A new phone pairs over the relay too: enter the pairing code the host shows you. The host sets the code and is the only party that accepts it.")).FontSize(k.Caption).TextColor(k.Muted)
		label := a.t("Connect")
		if a.busy {
			// One attempt at a time: the entry says it is working and
			// stops taking taps until the answer arrives.
			label = a.t("Connecting…")
		}
		actionButton(c, k, actionOptions{Label: label, Primary: true, Disabled: a.busy, OnClick: a.connect})
		ui.Text(c, a.linkText()).FontSize(k.Body).TextColor(k.Muted)
		actionButton(c, k, actionOptions{Label: a.t("Disconnect"), Disabled: !a.link.connected(), OnClick: a.disconnect})
	})
}

// languageSection switches the interface language in place. The phone reads the
// system language at start (main.go), but a reader whose phone is English and
// who wants the host's own wording — or the reverse — has no way to change the
// system setting without root. The two names are each language's own, so the
// choice reads the same whichever one is showing.
func (a *app) languageSection(c *ui.Context, k tokens) {
	ui.Column(c).Gap(k.Gap).Children(func() {
		ui.Text(c, a.t("Language")).FontSize(k.Caption).TextColor(k.Muted)
		ui.Row(c).Gap(k.GapSmall).AlignItems(ui.Center).Children(func() {
			for _, choice := range []struct{ language, name string }{
				{i18n.Chinese, "中文"},
				{i18n.English, "English"},
			} {
				choice := choice
				actionButton(c, k, actionOptions{
					Label:   choice.name,
					Primary: a.language == choice.language,
					OnClick: func() { a.setLanguage(choice.language) },
				})
			}
		})
	})
}

// setLanguage shows the interface in one language and keeps the screen. The
// choice outlives the run: MyGo keeps the tag and reports it from ChosenLocale
// on the next start, which is the value startupLanguage reads — without this a
// phone switched to Chinese came back in English on every start, because the
// only choice MyGo remembered was an older build's (after.md §5).
func (a *app) setLanguage(language string) {
	if a.language == language {
		return
	}
	a.language = language
	mygo.App.SetLocale(i18n.Native(language))
	a.repaint()
}

// frameGateSection is the entry to the measurement scene: it is a sub-screen,
// not a destination, because nothing of it is about the host.
func (a *app) frameGateSection(c *ui.Context, k tokens) {
	ui.Column(c).Gap(k.Gap).Children(func() {
		ui.Text(c, a.t("Frame gate")).FontSize(k.Caption).TextColor(k.Muted)
		ui.Text(c, a.t("Measures this client's own work per frame without a host. The display's frame times need a device and the measurement script.")).FontSize(k.Body).TextColor(k.Muted)
		actionButton(c, k, actionOptions{Label: a.t("Open the frame gate"), OnClick: func() {
			a.screen = screenGate
			a.repaint()
		}})
	})
}

// versionLine is what this build is: the one question a phone in a bug report
// has to answer without a shell.
func (a *app) versionLine(c *ui.Context, k tokens) {
	ui.Text(c, a.t("Version %s", appVersion())).FontSize(k.Caption).TextColor(k.Muted)
}

// filesView is the second destination: the open conversation's working
// directory, one level at a time. The host walks the directory and the phone
// lists what it is sent — it reads no disk of its own (AGENTS.md §3).
func (a *app) filesView(c *ui.Context) {
	k := phoneTokens(c.Theme())
	a.topBar(c, k, mobile.TopBarOptions{
		Title: a.t("Files"),
		Leading: func() {
			// "Up" is the directory above; leaving the tab is the
			// conversations destination's business.
			barEntry(c, k, barEntryOptions{Label: a.t("Up"), Disabled: a.fileDir == "", OnClick: a.upFiles})
		},
		Trailing: func() {
			barEntry(c, k, barEntryOptions{Label: a.t("Refresh"), Disabled: a.openSession == "", OnClick: a.refreshFiles})
		},
	})
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			switch {
			case a.openSession == "":
				a.emptyFiles(c, k, a.t("Open a conversation first."),
					a.t("The Files tab lists the working directory of the conversation you open."))
				return
			case a.files.loading && !a.files.loaded:
				a.emptyFiles(c, k, a.t("Loading project files…"), a.directoryLabel())
				return
			case a.files.problem != "" && !a.files.loaded:
				a.emptyFiles(c, k, a.files.problem, "")
				return
			}
			ui.Row(c).FillWidth().PaddingX(k.PagePadding).PaddingY(k.GapSmall).Children(func() {
				ui.Text(c, a.directoryLabel()).FontSize(k.Caption).TextColor(k.Muted).MaxLines(1)
			})
			entries := fileEntries(a.files.files, a.fileDir)
			if len(entries) == 0 {
				a.emptyFiles(c, k, a.t("This directory is empty."), "")
				return
			}
			for i, entry := range entries {
				entry := entry
				options := fileRowOptions{
					Name:      entry.Name,
					Directory: entry.Dir,
					// The hairline goes between rows, not under the last one.
					Separator: i < len(entries)-1,
				}
				if entry.Modified {
					options.Note = a.t("Modified")
				}
				if entry.Dir {
					options.OnClick = func() {
						a.fileDir = entry.Path
						a.repaint()
					}
				}
				fileRow(c, k, options)
			}
		})
	})
}

// emptyFiles is what the Files tab says instead of a tree.
func (a *app) emptyFiles(c *ui.Context, k tokens, heading, detail string) {
	ui.Column(c).Padding(k.PagePadding).Gap(k.Gap).Children(func() {
		ui.Text(c, heading).FontSize(k.Label).Bold()
		if detail != "" {
			ui.Text(c, detail).FontSize(k.Body).TextColor(k.Muted)
		}
	})
}

// directoryLabel is where in the working directory the Files tab stands: the
// conversation's own directory at the root, and the path under it from there on.
func (a *app) directoryLabel() string {
	if a.fileDir != "" {
		return a.fileDir
	}
	if a.files.root != "" {
		return a.files.root
	}
	return a.t("Working directory")
}

// newEntry is the top bar's "New": every conversation belongs to the host, so
// the phone asks the host for one (app.create) instead of adding a row of its
// own. The entry is one word on purpose: at 320 DIP an English "New
// conversation" squeezes the title between the two ends of the bar.
func (a *app) newEntry(c *ui.Context, k tokens) {
	label := a.t("New")
	if a.busy {
		label = a.t("Creating…")
	}
	barEntry(c, k, barEntryOptions{Label: label, Disabled: a.busy, OnClick: a.create})
}

// disconnectEntry is the top bar's "Disconnect": it ends this phone's link to
// the host and returns to the connect screen.
func (a *app) disconnectEntry(c *ui.Context, k tokens) {
	barEntry(c, k, barEntryOptions{Label: a.t("Disconnect"), OnClick: a.disconnect})
}

// languageEntry switches the interface language in place from the conversation
// list, where a reader is when they first notice the wording is wrong. It names
// the language it switches *to*, so the next tap is predictable; the Settings
// tab offers the same choice with both names spelled out.
func (a *app) languageEntry(c *ui.Context, k tokens) {
	label, next := "EN", i18n.English
	if a.language == i18n.English {
		label, next = "中文", i18n.Chinese
	}
	barEntry(c, k, barEntryOptions{Label: label, OnClick: func() { a.setLanguage(next) }})
}

func (a *app) sessionsView(c *ui.Context) {
	k := phoneTokens(c.Theme())
	a.topBar(c, k, mobile.TopBarOptions{
		Title:   a.t("Conversations"),
		Leading: func() { a.newEntry(c, k) },
		// One entry at the trailing end: two words do not fit at 320 DIP and
		// the second one lands on top of the first. The language switch lives
		// on the host row instead (sessionList).
		Trailing: func() { a.disconnectEntry(c, k) },
	})
	a.sessionList(c, k, false)
}

// sessionList is the conversation list: the host it belongs to and one row per
// conversation. The narrow screens put it under the top bar; the wide layout
// puts it in its own column. Both see the same rows and the same hairlines, so
// a conversation reads the same in either shape.
//
// markOpen marks the conversation whose transcript is on screen. The wide
// layout marks it because a list that never goes away is the only thing that
// says which conversation the right-hand pane belongs to; the narrow screens
// leave the list as it was, since the conversation is the whole window there.
func (a *app) sessionList(c *ui.Context, k tokens, markOpen bool) {
	rows := a.link.sessions()
	// One connection talks to one host, so the list names that host: a person
	// with a test host and the real one open in turn can tell them apart without
	// going back to the address field (device.md §6.2).
	if label := a.link.hostLabel(); label != "" {
		ui.Row(c).FillWidth().PaddingX(k.PagePadding).PaddingY(k.GapSmall).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.t("Host %s", label)).FontSize(k.Caption).TextColor(k.Muted)
			ui.Column(c).Grow(1) // keeps the switch at the row's far end
			a.languageEntry(c, k)
		})
	}
	if len(rows) == 0 {
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).Padding(k.PagePadding).Gap(k.Gap).Children(func() {
				// The destinations are the only navigation: a phone that is
				// not connected has no list to wait for, so it says where the
				// host is set instead of inviting a conversation that has
				// nowhere to be created.
				if !a.link.connected() {
					ui.Text(c, a.t("Not connected to a host.")).FontSize(k.Label).Bold()
					ui.Text(c, a.t("A conversation lives on the host: connect in Settings first.")).FontSize(k.Body).TextColor(k.Muted)
					actionButton(c, k, actionOptions{Label: a.t("Go to settings"), OnClick: func() { a.goTab(tabSettings) }})
					ui.Text(c, a.linkText()).FontSize(k.Caption).TextColor(k.Muted)
					return
				}
				ui.Text(c, a.t("No conversations yet")).FontSize(k.Label).Bold()
				ui.Text(c, a.t("Start one on the host; it appears here as soon as the host sends it.")).FontSize(k.Body).TextColor(k.Muted)
				ui.Text(c, a.linkText()).FontSize(k.Caption).TextColor(k.Muted)
			})
		})
		return
	}
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Children(func() {
			for i, row := range rows {
				row := row
				conversationRow(c.Key(row.ID), k, rowOptions{
					Title:    row.Title,
					Subtitle: a.subtitleWithTime(row),
					// The hairline goes between rows, not under the last one:
					// the list ends where its last row does.
					Separator: i < len(rows)-1,
					Selected:  markOpen && row.ID == a.openSession,
					OnClick:   func() { a.open(row.ID) },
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
	k := phoneTokens(c.Theme())
	title := a.t("Conversations")
	if a.openSession != "" {
		title = a.t("Conversation")
		if session, ok := a.link.session(a.openSession); ok {
			title = sessionTitle(session)
		}
	}
	a.topBar(c, k, mobile.TopBarOptions{
		Title:    title,
		Leading:  func() { a.newEntry(c, k) },
		Trailing: func() { a.disconnectEntry(c, k) },
	})
	ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
		// The seam is the list's own right border: the column keeps ListWidth
		// edge to edge and the conversation gets exactly the rest, which
		// never gets narrower than a portrait phone (tokens.go).
		ui.Column(c).Width(k.ListWidth).Shrink(0).BorderWidth(0, k.Hairline, 0, 0).BorderColor(k.Border).Children(func() {
			a.sessionList(c, k, true)
		})
		ui.Column(c).Grow(1).Basis(0).Children(func() {
			if a.openSession == "" {
				a.emptyConversation(c, k)
				return
			}
			a.transcriptPane(c, k)
		})
	})
}

// emptyConversation is the right-hand pane before a conversation is chosen:
// the list stays usable, and the pane says what it wants instead of showing an
// empty transcript under a bar that names nothing.
func (a *app) emptyConversation(c *ui.Context, k tokens) {
	ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Padding(k.PagePadding).Gap(k.Gap).Children(func() {
		ui.Text(c, a.t("No conversation open")).FontSize(k.Label).Bold().TextAlign(ui.Center)
		ui.Text(c, a.t("Choose a conversation on the left; the phone only shows what the host sends.")).FontSize(k.Body).TextColor(k.Muted).TextAlign(ui.Center)
		if a.notice != "" {
			ui.Text(c, a.notice).FontSize(k.Caption).TextColor(k.Muted).TextAlign(ui.Center)
		}
	})
}

// subtitleWithTime adds how long ago the conversation moved, in whole seconds
// through the shared duration format (AGENTS.md §4).
func (a *app) subtitleWithTime(row sessionRow) string {
	if row.Updated.IsZero() {
		return row.Subtitle
	}
	ago := time.Since(row.Updated)
	if ago < 0 {
		ago = 0
	}
	elapsed := i18n.Duration(a.language, ago.Milliseconds())
	if row.Subtitle == "" {
		return elapsed
	}
	return fmt.Sprintf("%s, %s", row.Subtitle, elapsed)
}

func (a *app) transcriptView(c *ui.Context) {
	k := phoneTokens(c.Theme())
	title := a.t("Conversation")
	if session, ok := a.link.session(a.openSession); ok {
		title = sessionTitle(session)
	}
	a.topBar(c, k, mobile.TopBarOptions{
		Title: title,
		Leading: func() {
			barEntry(c, k, barEntryOptions{Label: a.t("Back"), OnClick: a.back})
		},
		Trailing: func() { a.disconnectEntry(c, k) },
	})
	a.transcriptPane(c, k)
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
	rows := a.link.transcript(a.openSession)
	status := a.link.status(a.openSession)
	ui.Column(c).Fill().Children(func() {
		ui.Scroll(c).Grow(1).Basis(0).Children(func() {
			// The column fills the width the window gives it, and the composer row
			// fills the column: on a landscape phone (2400x1080) a composer sized by
			// its own content sits in the left corner and leaves half the screen
			// empty (docs/investigations/mobile-shapes-2026-12-01/report.md).
			ui.Column(c).FillWidth().Padding(k.PagePadding).Gap(k.Gap).Children(func() {
				if len(rows) == 0 {
					ui.Text(c, a.t("This conversation has no messages yet.")).FontSize(k.Body).TextColor(k.Muted)
				}
				for _, row := range rows {
					// The author line and the copy entry stay on the page, above
					// the bubble: a tap target on a tinted face would have to fight
					// the tint for its own contrast, and a finger looks for the
					// copy in the same place on every message.
					ui.Column(c).Gap(k.GapSmall).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
							ui.Text(c, a.author(row)).FontSize(k.Caption).TextColor(k.Muted).Grow(1)
							if row.Text != "" {
								a.copyEntry(c, row)
							}
						})
						for _, part := range row.Parts {
							if part.Row == nil {
								messageBubble(c, k, bubbleOptions{
									Body: part.Text,
									// "You" is the reader's own side (model.go authorLabel).
									Mine: row.Author == "You",
								})
								continue
							}
							a.stepRow(c, k, *part.Row)
						}
					})
				}
				if a.notice != "" {
					// The notice is already phrased for the reader: describe (failure.go)
					// translated it where the failure was caught.
					ui.Text(c, a.notice).FontSize(k.Caption).TextColor(k.Muted)
				}
				a.statusLines(c, k, rows, status)
			})
		})
		// 排队与后台任务不属于历史：滚动历史时它们留在原处，就在输入框上方。
		ui.Column(c).FillWidth().Shrink(0).PaddingX(k.PagePadding).Gap(k.GapSmall).Children(func() {
			a.waitingLines(c, k, status)
		})
		ui.Divider(c)
		ui.Column(c).FillWidth().Shrink(0).Padding(k.PagePadding).Children(func() {
			ui.Row(c).FillWidth().Gap(k.GapSmall).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Grow(1).Basis(0).Children(func() {
					ui.TextInput(c, &a.draft).FillWidth().Placeholder(a.t("Message the host"))
				})
				// The stop entry is there exactly while the host is running a
				// turn: a request the host has already settled has nothing to
				// cancel, and a stopped one names the phase it is in
				// (docs/investigations/relay-only-2026-12-01/polish.md §4).
				if running, stopping := a.link.runState(a.openSession); running {
					label := a.t("Stop")
					if stopping {
						label = a.t("Stopping…")
					}
					actionButton(c, k, actionOptions{Label: label, Disabled: stopping, OnClick: a.stopRun})
				}
				// A send with nothing in the field cannot do anything, so the
				// button says so: half opacity and no tap, instead of a tap
				// that quietly returns.
				actionButton(c, k, actionOptions{
					Label:    a.t("Send"),
					Primary:  true,
					Disabled: strings.TrimSpace(a.draft) == "",
					OnClick:  a.send,
				})
			})
		})
	})
}

// statusLines are what the conversation says about itself at its end: whether
// the host is still working, and what the last turn cost. They belong to the
// history and scroll with it; the queue and the background tasks do not
// (survey.md §1, 要点 2).
//
// A domain the host has not answered for leaves its line out. A zero would read
// as a measurement — "0 Token/s" says the turn generated nothing rather than
// that this phone never read the metrics domain.
func (a *app) statusLines(c *ui.Context, k tokens, rows []transcriptRow, status conversationStatus) {
	if status.Running {
		// 已用时每秒走一格：一秒一帧是这条读数要的全部代价。
		c.After(time.Second)
		line := a.t("Running")
		if status.Stopping {
			line = a.t("Stopping…")
		}
		if step := a.currentStep(rows); step != "" {
			line += " " + step
		}
		if !status.Since.IsZero() {
			line += ", " + a.t("Time taken") + " " + i18n.Duration(a.language, time.Since(status.Since).Milliseconds())
		}
		ui.Text(c, line).FontSize(k.Caption).TextColor(k.Muted).Label(line)
	}
	if !status.Running && status.Duration == 0 && !status.TokensKnown && !status.SpeedKnown {
		return
	}
	timing, speed := "", ""
	if status.Duration > 0 {
		timing = a.t("Time taken") + " " + i18n.Duration(a.language, status.Duration.Milliseconds())
	}
	if status.SpeedKnown {
		speed = a.t("%s Token/s", strings.TrimSuffix(fmt.Sprintf("%.1f", status.Speed), ".0"))
	}
	tokens := "—"
	if status.TokensKnown {
		tokens = a.t("%s Token", fmt.Sprintf("%d", status.Tokens))
	}
	// 窄于 400 DIP 时三项一行放不下：时长与速度一行，tokens 一行
	// (survey.md §4b)。
	width, _ := c.Size()
	first := joinReading(timing, speed)
	if width >= narrowReadings || first == "" {
		ui.Text(c, joinReading(first, tokens)).FontSize(k.Caption).TextColor(k.Muted)
		return
	}
	ui.Text(c, first).FontSize(k.Caption).TextColor(k.Muted)
	ui.Text(c, tokens).FontSize(k.Caption).TextColor(k.Muted)
}

// narrowReadings is the width under which a reading with three parts takes two
// lines: 328 DIP of usable width holds two of them and cuts the third.
const narrowReadings = 400

// waitingLines are the two bars that sit above the composer: what is queued
// behind the running turn and what is running in the background. Neither is
// history, so neither scrolls with it.
func (a *app) waitingLines(c *ui.Context, k tokens, status conversationStatus) {
	if len(status.Queue) > 0 {
		line := a.t("%d queued", len(status.Queue))
		ui.Text(c, line).FontSize(k.Caption).TextColor(k.Muted).Label(line)
	}
	if len(status.Background) > 0 {
		line := a.t("%d background tasks", len(status.Background))
		ui.Text(c, line).FontSize(k.Caption).TextColor(k.Muted).Label(line)
	}
}

// currentStep is the step the host is working on, for the running line: the last
// step of the conversation while it is still running.
func (a *app) currentStep(rows []transcriptRow) string {
	for i := len(rows) - 1; i >= 0; i-- {
		parts := rows[i].Parts
		for j := len(parts) - 1; j >= 0; j-- {
			if parts[j].Row == nil {
				continue
			}
			step := *parts[j].Row
			if step.Status != transcript.StatusRunning {
				continue
			}
			line := ""
			if step.Label != "" {
				line = a.t(step.Label)
			}
			if step.Detail != "" {
				if line != "" {
					line += " "
				}
				line += a.stepTarget(step)
			}
			return line
		}
	}
	return ""
}

// stepTarget is the object of a step as a sentence reads it: a file's own name,
// anything else as it came.
func (a *app) stepTarget(step transcript.Row) string {
	if step.File {
		return transcript.Basename(step.Detail)
	}
	return step.Detail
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
func (a *app) stepRow(c *ui.Context, k tokens, step transcript.Row) {
	label := ""
	if step.Label != "" {
		label = a.t(step.Label)
	}
	detail, spoken := step.Detail, step.Detail
	if step.File {
		detail = transcript.Basename(step.Detail)
	}
	meta := a.stepMeta(step)
	accessible := label
	if spoken != "" {
		if accessible != "" {
			accessible += ": "
		}
		accessible += spoken
	}
	if meta != "" {
		if accessible != "" {
			accessible += ", "
		}
		accessible += meta
	}
	stepRow(c.Key("step:"+step.ID), k, stepOptions{
		Label: label, Detail: detail, Meta: meta,
		Failed: step.Status == transcript.StatusFailed,
		Body:   step.Body, Accessible: accessible,
	})
}

// stepMeta is the row's second line: how the step ended rather than what it
// touched. An exit code and a duration on the first line would truncate the
// object on every real command (survey.md §4b).
func (a *app) stepMeta(step transcript.Row) string {
	parts := make([]string, 0, 5)
	switch step.Status {
	case transcript.StatusRunning:
		parts = append(parts, a.t("Running"))
	case transcript.StatusInterrupted:
		parts = append(parts, a.t("Interrupted"))
	}
	if step.ExitCode != nil {
		parts = append(parts, a.t("Exit code: %d", *step.ExitCode))
	}
	if step.Duration > 0 {
		parts = append(parts, i18n.Duration(a.language, step.Duration.Milliseconds()))
	}
	if step.ReadLines > 0 {
		parts = append(parts, a.t("%d lines", step.ReadLines))
	}
	if step.Change != nil {
		parts = append(parts, fmt.Sprintf("+%d -%d", step.Change.Additions, step.Change.Deletions))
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
type copyState struct {
	result string
	fresh  bool
	until  time.Time
}

// copyEntry copies one message's body. The phone draws its own text, so it has
// no system selection menu: a long press selects nothing and nothing offers
// "Copy", which left the reader unable to take a reply off the screen
// (docs/investigations/relay-only-2026-12-01/polish.md §4). One tap on the
// message's own entry writes that one body to the system clipboard and says so
// where the tap landed, rather than in a toast that would cover the composer.
func (a *app) copyEntry(c *ui.Context, row transcriptRow) {
	k := phoneTokens(c.Theme())
	button := ui.ButtonBase(c.Key("copy:" + row.ID)).Height(k.TapTarget).PaddingX(k.ButtonPadX).Radius(k.ButtonRadius)
	if button.Pressed() {
		button.Background(k.Hit)
	}
	state := ui.Local(button, "copied", func() copyState { return copyState{} })
	if state.fresh {
		state.fresh = false
		state.until = c.Now().Add(copyFeedback)
	}
	label, color := a.t("Copy"), k.Accent
	if state.result != "" {
		if c.Now().Before(state.until) {
			label = a.t(state.result)
			if state.result != "Copied" {
				color = k.Danger
			}
			c.After(state.until.Sub(c.Now()))
		} else {
			state.result = ""
		}
	}
	// The button paints its own label: Label only names it for assistive
	// technology, so a button with no children is read out and drawn as
	// nothing (the first build of this entry shipped exactly that way).
	button.Label(label).Children(func() {
		ui.Text(c, label).FontSize(k.Caption).TextColor(color)
	})
	if !button.Clicked() {
		return
	}
	text := row.Text
	c.WriteClipboardThen(text, func(err error) {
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

func (a *app) author(row transcriptRow) string {
	switch row.Author {
	case "You":
		return a.t("You")
	case "GCode":
		return a.t("GCode")
	}
	return row.Author
}

func (a *app) paintGate(c *ui.Context) {
	k := phoneTokens(c.Theme())
	a.topBar(c, k, mobile.TopBarOptions{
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
	ui.Scroll(c).Fill().Children(func() {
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
			ui.Text(c, a.t("This is the Go side only. Display frame times and dropped frames need a device: run scripts/mobile-frame-gate and record its report.")).FontSize(k.Caption).TextColor(k.Muted)
			if a.notice != "" {
				// The notice is already phrased for the reader: describe (failure.go)
				// translated it where the failure was caught.
				ui.Text(c, a.notice).FontSize(k.Caption).TextColor(k.Muted)
			}
		})
	})
}
