package desktop

import (
	"crypto/rand"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/workbench"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
type sideComposerState struct {
	composerControls
	configSequence uint64
	configPending  map[uint64]bool
	Draft          string
	Attachments    []contracts.Attachment
	Input          ui.Handle
	Surface        ui.Handle
	Pending        *sidePendingSend
	Failure        string
	Importing      int
	FocusPending   bool
	FooterUsage    composerUsageState
}

type sidePendingSend struct {
	RequestID, Draft string
	Attachments      []contracts.Attachment
	Queued           bool
}

func (a *App) sideComposer(sessionID string) *sideComposerState {
	if a.sideComposers == nil {
		a.sideComposers = make(map[string]*sideComposerState)
	}
	if a.sideComposers[sessionID] == nil {
		a.sideComposers[sessionID] = &sideComposerState{}
	}
	return a.sideComposers[sessionID]
}

func (a *App) dismissSideComposer(id string) {
	if a.rewrite != nil && a.rewrite.side != nil && a.rewrite.sessionID == id {
		a.cancelRewrite()
	}
	if state := a.sideComposers[id]; state != nil {
		state.modelMenu = false
		state.effortMenu = false
		state.modelQuery = ""
		state.FocusPending = false
	}
}

func (a *App) sideCommandFinished(command contracts.Command, err error) bool {
	if command.Kind == "session.update" && command.Session != nil {
		state := a.sideComposers[command.Session.ID]
		if state != nil && state.configPending[command.Version] {
			delete(state.configPending, command.Version)
			if err != nil {
				state.Failure = err.Error()
			}
			return true
		}
	}
	if command.Kind != "message.send" || command.Send == nil {
		return false
	}
	state := a.sideComposers[command.Send.SessionID]
	if state == nil || state.Pending == nil || state.Pending.RequestID != command.Send.RequestID {
		return false
	}
	pending := state.Pending
	state.Pending = nil
	if err != nil {
		state.Failure = err.Error()
		if state.Draft == "" && len(state.Attachments) == 0 {
			state.Draft = pending.Draft
			state.Attachments = append([]contracts.Attachment(nil), pending.Attachments...)
		}
		return true
	}
	state.Failure = ""
	return true
}

func (a *App) sendSideMessage(session contracts.Session, state *sideComposerState, text string) bool {
	if session.SubagentType != "" {
		state.Failure = a.t("Subagent conversations are read-only.")
		return false
	}
	if state.Pending != nil || state.Importing > 0 || (strings.TrimSpace(text) == "" && len(state.Attachments) == 0) {
		return false
	}
	id := "side:" + rand.Text()
	a.clearPrediction(session.ID)
	if a.rewrite != nil && a.rewrite.side == state {
		a.cancelRewrite()
	}
	busy := session.Status == contracts.Working || session.Status == contracts.AwaitingInput
	delivery := ""
	if busy && a.activeTurnSend() == "steer" {
		delivery = "steer"
	}
	state.Pending = &sidePendingSend{RequestID: id, Draft: text, Attachments: append([]contracts.Attachment(nil), state.Attachments...), Queued: busy}
	state.Failure = ""
	command := contracts.Command{Kind: "message.send", ProjectID: session.ProjectID, Send: &contracts.SendRequest{
		RequestID: id, SessionID: session.ID, ProjectID: session.ProjectID, DeviceID: session.DeviceID,
		ModelID: state.modelID, ReasoningLevel: state.reasoning, Delivery: delivery,
		Branch: session.Branch, WorktreeID: session.WorktreeID, Text: strings.TrimSpace(text), Attachments: append([]contracts.Attachment(nil), state.Attachments...),
	}}
	state.Draft, state.Attachments = "", nil
	a.stageLocalSend(command)
	a.dispatch(command)
	return state.Failure == ""
}

// sideTranscriptCache returns the projection cache of a side pane, kept with
// the pane so its rows are not re-projected on every frame.
func (a *App) sideTranscriptCache(sessionID string) *transcriptCache {
	if a.sideTranscripts == nil {
		a.sideTranscripts = map[string]*transcriptCache{}
	}
	cache := a.sideTranscripts[sessionID]
	if cache == nil {
		cache = &transcriptCache{prefix: "side:" + sessionID + ":"}
		a.sideTranscripts[sessionID] = cache
	}
	return cache
}

// sideTranscript mounts the same native message renderer in a workspace tab.
// Scroll and fold identities belong to this pane, so opening an agent never
// navigates the central conversation or replaces its draft and selection.
func (a *App) sideTranscript(sessionID string) {
	var session contracts.Session
	for _, candidate := range a.state.Sessions {
		if candidate.ID == sessionID {
			session = candidate
			break
		}
	}
	if session.ID == "" {
		return
	}
	state := a.sideComposer(sessionID)
	if len(state.configPending) == 0 {
		state.modelID, state.reasoning = session.ModelID, session.ReasoningLevel
	}
	// The pane's rows are its own: joined and projected like the central
	// transcript's, with identities prefixed so a fold opened here does not
	// open in the conversation behind it.
	cache := a.sideTranscriptCache(sessionID)
	messages := cache.entriesFor(a.state.Revision, sessionID, a.projectedMessages(sessionID), a.state.Settings.General.CompactMode)
	conversation := cache.conversationFor(messages, a.state.Settings.General.CompactMode)
	if _, _, working := a.workingState(sessionID); len(conversation) == 0 && working {
		conversation = []conversationRow{{Key: "side:" + sessionID + ":working", Message: -1, Trailer: true}}
	}
	a.prepareTranscriptMarkdown()
	root := ui.Column().Key("side-transcript:"+sessionID).Style(s.Width(s.Fill), s.Height(s.Fill))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
	list := ui.Local(root, "messages", func() ui.ListState { return ui.ListState{FollowEnd: true} })
	list.Key = func(i int) any { return conversation[i].Key }
	a.transcriptListScope(root, list, sessionID, func() {
		defer a.sessionStorageNotice(session)
		pane := transcriptPane{cache: cache, scope: "side:" + sessionID, session: sessionID}
		a.transcriptScope(pane.scope, func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.sessionDetailsLoadingPlaceholder(sessionID) && !a.hasLocalSend(sessionID) {
				// A load younger than the reveal delay keeps the resting
				// layout; the scheduled repaint decides whether it stays.
				ui.Column().Style(s.Grow(1), s.Width(s.Fill))
			} else if a.sessionDetailsAreLoading(sessionID) && !a.hasLocalSend(sessionID) {
				// TODO(mygo 1.0): .Opacity(a.sessionDetailsLoadingOpacity(sessionID)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Opacity(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Opacity(a.sessionDetailsLoadingOpacity(sessionID))).Children(func() {
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr("Loading conversation…")).Style(s.TextColor(a.palette.Muted))
				})
			} else {
				ui.List(list, len(conversation), func(i int) {
					a.transcriptRowView(pane, messages, conversation, i, transcriptRowLayout{padding: 16, nested: true})
				}).Style(s.Grow(1), s.Width(s.Fill), s.Gap(0), s.Padding(20, 0))
			}
		})
		if session.SubagentType != "" {
			a.subagentTranscriptFooter(session)
			ui.Box().Style(s.Height(composerBottomInset))
			return
		}
		a.sideQueuedMessages(sessionID, state)
		a.sideComposerView(session, state)
	})
}

func (a *App) subagentTranscriptFooter(session contracts.Session) {
	label := session.ModelID
	for _, candidate := range a.state.Models {
		if candidate.ID == session.ModelID {
			label = a.runtimeModelLabel(candidate)
			break
		}
	}
	if session.ReasoningLevel != "" {
		label += " " + tr(session.ReasoningLevel)
	}
	ui.Row().Key("subagent-footer:"+session.ID).Style(s.Width(s.Fill), s.Padding(12, 16, 0, 16), s.Gap(6), s.Align(s.Start)).Children(func() {
		ui.Column().Key("subagent-footer-info:"+session.ID).Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			// TODO(mygo 1.0): .Gap(design.Metrics().Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(design.Metrics().Gap), s.Align(s.Center)).Children(func() {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(label).Key("subagent-model:"+session.ID).Style(s.MaxWidth(s.Percent(100)), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if stats := a.metricsFor(session.ID, ""); metricsAvailable(stats) {
					ui.Row().Key("subagent-metrics:"+session.ID).Style(s.MinWidth(0), s.MarginStart(s.AutoMargin)).Children(func() {
						a.metricsGroup("conversation-metrics:"+session.ID, stats, false)
					})
				}
			})
			if decision := a.subagentDecisionForSession(session.ID); decision != nil {
				a.modelDecisionDetails("subagent-decision:"+session.ID, decision)
			}
		})
		if session.Status == contracts.Working || session.Status == contracts.AwaitingInput {
			// TODO(mygo 1.0): controlStopButton no longer takes a context: give the key to the element it makes with .Key
			a.controlStopButton(tr("Stop response in ") + session.Title).
				OnClick(func() { a.stopSideMessage(session.ID) })
		}
	})
}

func (a *App) sideComposerView(session contracts.Session, state *sideComposerState) {
	c := ui.Current()
	if session.SubagentType != "" {
		return
	}
	controls := a.sideControls(session.ID, state)
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	viewport, _ := c.Size()
	columns := allocatePanels(viewport, a.shownSidebarWidth(), a.filesWidth, a.rightWidth, a.fit, a.rightExpanded)
	transcriptWidth := float32(a.state.Settings.Appearance.TranscriptWidth)
	if transcriptWidth <= 0 {
		transcriptWidth = 736
	}
	outerWidth := composerOuterWidth(columns.Right, transcriptWidth, false)
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		// TODO(mygo 1.0): .MaxWidth(outerWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(outerWidth), s.AlignSelf(s.Center), s.Padding(0, 16, 16, 16)).Children(func() {
			if a.questionComposer(session.ID, "side:"+session.ID) {
				return
			}
			running := session.Status == contracts.Working || session.Status == contracts.AwaitingInput
			canSend := state.Pending == nil && state.Importing == 0 && state.modelID != "" && composerHasContent(state.Draft, len(state.Attachments))
			mode := composerSend
			switch {
			case running && !canSend:
				mode = composerStop
			case running && a.activeTurnSend() == "queue":
				mode = composerQueue
			case running:
				mode = composerSteer
			}
			a.composerAttachedPanels(session, "side")
			// TODO(mygo 1.0): ui.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
			a.nativeComposerSurface(composerSurfaceProps{
				keyPrefix: "side:" + session.ID + ":",
				draft:     &state.Draft, input: &state.Input, surface: &state.Surface, controls: controls,
				inputLabel: tr("Message to ") + session.Title, attachLabel: tr("Attach files to ") + session.Title,
				sendLabel: tr("Send message to ") + session.Title, stopLabel: tr("Stop response in ") + session.Title,
				steerLabel: "Steer the running response", queueLabel: "Queue for the next turn", sendMode: mode,
				running:   running,
				canSend:   canSend,
				widthHint: max(0, outerWidth-32),
				autofocus: true, focusPending: &state.FocusPending, stopWithEscape: a.state.Settings.General.StopWithEscape,
				renderStaged: func() {
					if len(state.Attachments) > 0 {
						ui.Row().Style(s.Wrap(true), s.Padding(12, 16, 0, 16), s.Gap(6)).Children(func() {
							for _, item := range state.Attachments {
								// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
								c.Key(item.ID)
								ui.Row().Style(s.Align(s.Center)).Children(func() {
									a.attachmentChip(item, false)
									attachmentDismissButton(tr("Remove side attachment: ") + item.Name).OnClick(func() {
										for i, candidate := range state.Attachments {
											if candidate.ID == item.ID {
												state.Attachments = append(state.Attachments[:i], state.Attachments[i+1:]...)
												break
											}
										}
									})
								})
							}
						})
					}
				},
				onSend: func(text string) bool { return a.sendSideMessage(session, state, text) }, onStop: func() { a.stopSideMessage(session.ID) },
				onChooseAttach: func() { a.sideAttachmentWork(session.ID, state, contracts.AttachmentImportRequest{}, true) },
				onPaste:        func(services ui.Services) bool { return a.pasteSideAttachments(session.ID, state, services) },
				onFilesDrop: func(paths []string) {
					a.sideAttachmentWork(session.ID, state, contracts.AttachmentImportRequest{Paths: paths}, false)
				},
				onMention: func(file workbench.FileDrag) { state.Draft += " @" + file.Path },
			})
			ui.Box().Style(s.Height(8), s.NoShrink(true))
			ui.Row().Style(s.Width(s.Fill), s.Height(composerFooterHeight), s.Margin(0, 0, -8, 0), s.Justify(s.End), s.Padding(0, 10, 0, 4)).Children(func() {
				a.conversationMetricsView(session.ID)
				a.composerUsage(session, &state.FooterUsage, true)
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if state.Failure != "" {
				// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(state.Failure).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Danger)), s.Margin(6, 12, 0, 12))
			}
		})
		// Share the central composer's bottom inset so both pills align.
		ui.Box().Style(s.Height(composerBottomInset))
	})
}

func (a *App) stopSideMessage(id string) {
	for _, session := range a.state.Sessions {
		if session.ID == id && (session.Status == contracts.Working || session.Status == contracts.AwaitingInput) {
			a.dispatch(contracts.Command{Kind: "message.stop", SessionID: id})
			return
		}
	}
}

func (a *App) sideQueuedMessages(id string, state *sideComposerState) {
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for _, queued := range a.state.Queue {
		// A steering row is already the user's message in the pane above.
		if queued.SessionID != id || !isUserQueuedMessage(queued) || queued.Delivery == "steer" {
			continue
		}
		q := queued
		row := ui.Row().Style(s.Width(s.Fill), s.Padding(6, 16), s.Gap(8), s.Align(s.Center)).Children(func() {
			icon("queue-drag-handle", 14)
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(q.Text).Style(s.SingleLine(true), s.Grow(1), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
			if a.state.Runtime != nil {
				iconButton("queue-send", tr("Send now (interrupt)")).OnClick(func() {
					a.dispatch(contracts.Command{Kind: "queue.send", ID: q.ID})
				})
			}
			iconButton("pen", tr("Edit queued side message")).OnClick(func() {
				state.Draft = q.Text
				state.Attachments = append([]contracts.Attachment(nil), q.Attachments...)
				state.FocusPending = true
				a.dispatch(contracts.Command{Kind: "queue.remove", ID: q.ID})
			})
			iconButton("close", tr("Remove queued side message")).OnClick(func() { a.dispatch(contracts.Command{Kind: "queue.remove", ID: q.ID}) })
		})
		a.queueDragTarget(row, q.SessionID, q.ID)
	}
}
