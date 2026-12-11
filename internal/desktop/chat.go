package desktop

import (
	"strings"
	"time"
	"unicode/utf8"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	"gcode/internal/linktarget"
	"gcode/internal/workbench"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const (
	composerBottomInset      = float32(24)
	transcriptListTopPadding = float32(28)
)

func (a *App) chatView() {
	c := ui.Current()
	composerFocused := a.composer.focused
	for _, side := range a.sideComposers {
		composerFocused = composerFocused || side.Input.focused
	}
	if !composerFocused && !a.findVisibility().Get() {
		// Escape cancels a live pane drag before it is a request to stop the
		// run: a drag that crossed a limit must be undoable without asking the
		// engine to end a turn the user never meant to touch.
		// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
		c.OnShortcut(0, ui.KeyEscape, func() {
			if a.cancelPaneDrag() {
				return
			}
			if a.state.Settings.General.StopWithEscape {
				a.stopRun()
			}
		})
	}
	messages := a.transcriptCache.entriesFor(a.state.Revision, a.sessionID, a.projectedMessages(a.sessionID), a.state.Settings.General.CompactMode)
	rows := a.transcriptCache.conversationFor(messages, a.state.Settings.General.CompactMode)
	reserve, _ := a.infoVisibility()

	// The blank canvas is the route with no selected session. A send starts
	// the handoff immediately (launchingNewSession) instead of waiting for
	// the host to mint the session, so the composer answers the key at once.
	docked := a.sessionID != "" || a.launchingNewSession || a.hasLocalSend(a.sessionID)
	reduced := a.reduceMotion()
	if !docked && a.composerDock.docked {
		// Navigation reveals a new empty editor, rather than moving the old
		// session's placeholder through its compact insets and controls.
		a.composerDock.snap(false, c.Now())
		a.composerHandoff = composerHandoff{}
	}
	frame := a.composerDock.tick(c.Now(), docked, reduced)
	if reduced {
		// Without motion the pill switches modes in one frame: the handoff
		// must not morph its height over the hidden clock.
		a.composerHandoff = composerHandoff{}
	} else if frame.Flipped && frame.Active && a.composerPillHeight > 0 {
		a.composerHandoff = composerHandoff{
			Amount: 1, Height: a.composerPillHeight,
			Expanded: a.composerExpanded, Hero: !frame.Previous,
		}
	} else if a.composerHandoff.Amount > 0 {
		if a.composerHandoff.Hero {
			a.composerHandoff.Amount = 1 - frame.Amount
		} else {
			a.composerHandoff.Amount = frame.Amount
		}
		if !frame.Active {
			a.composerHandoff.Amount = 0
		}
	}
	if frame.Active {
		// TODO(mygo 1.0): c.AnimationFrame is gone: an animated value (ui.NewAnimated, ui.Spring) or ui.OnFrame asks for frames while it moves; in a Draw, p.RepaintNext()
		c.AnimationFrame()
	}
	a.composerFrame = frame

	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	root := ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.Align(s.Stretch), s.Overflow(s.Clip))
	a.acknowledgeConversationPress(root)
	a.paintConversationBackground(root, 1-frame.Dissolve)
	if a.messages == nil {
		a.messages = newTranscriptScroll()
	}
	scroll := a.messages
	root.DrawOver(func(_ *ui.Painter, bounds ui.Rect) { a.conversationViewport = bounds })
	root.Children(func() {
		// TODO(mygo 1.0): .Padding(reserve) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, reserve, 0, 0)).Children(func() {
			ui.Show(a.findVisibility().Get, func() { a.conversationFindBar(messages, rows) })
		})
		showRail := false
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if docked {
			transcript := ui.Column().Key("chat-transcript").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
			if frame.Transcript < .999 && len(messages) == 0 {
				// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
				transcript.Style(ui.LiveOpacity(frame.Transcript))
			}
			transcript.Children(func() {
				defer a.sessionStorageNotice(a.currentSession())
				if a.sessionDetailsLoadingPlaceholder(a.sessionID) && !a.hasLocalSend(a.sessionID) {
					// A load younger than the reveal delay keeps the resting
					// layout; the scheduled repaint decides whether it stays.
					ui.Spacer().Style(s.Grow(1))
					return
				}
				if a.sessionDetailsAreLoading(a.sessionID) && !a.hasLocalSend(a.sessionID) {
					ui.Spacer().Style(s.Grow(1))
					// TODO(mygo 1.0): .Opacity(a.sessionDetailsLoadingOpacity(a.sessionID)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Opacity(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Opacity(a.sessionDetailsLoadingOpacity(a.sessionID))).Children(func() {
						// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Spinner().Key("conversation-loading").Label(tr("Loading conversation…")).Style(s.TextColor(a.palette.Muted))
					})
					ui.Spacer().Style(s.Grow(1))
					return
				}
				if len(messages) == 0 {
					ui.Spacer().Style(s.Grow(1))
					return
				}
				showRail = true
				a.prepareTranscriptMarkdown()
				width := float32(a.state.Settings.Appearance.TranscriptWidth)
				if width <= 0 {
					width = 736
				}
				pane := transcriptPane{cache: &a.transcriptCache, scope: a.sessionID, session: a.sessionID}
				a.transcriptScope(a.sessionID, func() {
					// Reserve the card inside the content; the scroll viewport
					// and its scrollbar still reach the conversation pane edge.
					// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
					// TODO(mygo 1.0): .Padding(reserve) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					a.transcriptList(scroll, rows, func(i int) {
						a.transcriptRowView(pane, messages, rows, i, transcriptRowLayout{
							width: width, padding: 24, viewport: a.chatWidth - reserve,
						})
					}).Key("chat-transcript-list").
						Style(s.Grow(1), s.Width(s.Fill), s.Gap(0), s.Padding(transcriptListTopPadding, reserve, 24, 0))
				})
				ui.Show(func() bool { return !scroll.viewport().atEnd }, func() {
					// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
					// TODO(mygo 1.0): .Right(reserve + 12) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Right(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					iconButton("arrow-down", tr("Back to latest")).
						Style(s.Position(s.Absolute), s.Top(0), s.Right(reserve+12)).OnClick(func() { scroll.jump(0, 0, true) })
				})
			})
		} else {
			ui.Spacer().Style(s.Grow(1))
		}
		if showRail {
			a.messageRail(a.transcriptCache.rail, scroll, root.Size())
		}
		a.composerView(!docked)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if frame.Amount < .999 {
			// The blank canvas centers the composer between the transcript
			// area and an equal flexible band below it. The band collapses
			// with the dock clock, so the block travels to the bottom in
			// layout: hit testing, carets and overlays follow it exactly, and
			// a content-height change in the same frame cannot make it lag.
			// TODO(mygo 1.0): .Grow(1 - frame.Amount) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Grow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Spacer().Style(s.Grow(1-frame.Amount), s.MinHeight(0))
		}
		ui.Box().Style(s.Height(composerBottomInset))
	})
}

func (a *App) acknowledgeConversationPress(root ui.Element) {
	c := ui.Current()
	// TODO(mygo 1.0): c.InputPressActivity is not in 1.0's *ui.Context
	input := c.InputPressActivity()
	if input.DownSerial == a.conversationPressSerial {
		return
	}
	a.conversationPressSerial = input.DownSerial
	if !input.PrimaryDown || a.sessionID == "" {
		return
	}
	// TODO(mygo 1.0): PointerPosition is gone: .OnPointerMove(func(x, y float32) { … }), or X and Y of .OnPointer's ui.PointerEvent
	if _, _, inside := root.PointerPosition(); inside {
		a.markSessionRead(a.sessionID)
	}
}

// userMessage renders a user message's bubble: its blocks, attachments and
// annotations. The bubble shares the transcript's selection scope rather than
// opening its own, so a selection crosses its blocks the way the list's rows
// do.
func (a *App) userMessage(m contracts.Message) {
	c := ui.Current()
	ui.Column().Style(s.Width(s.Fill), s.Align(s.End)).Children(func() {
		if a.userMessageEditor(m) {
			return
		}
		bubbleHovered := a.userMessageBubble(m)
		actions := ui.Row().Key("user-message-actions:"+m.ID).Style(s.Padding(4, 0, 0, 0), s.Gap(6), s.Align(s.Center))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if !bubbleHovered && !actions.Hovered() && !actions.FocusWithin() {
			// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
			actions.Style(ui.LiveOpacity(0))
		}
		actions.Children(func() {
			if !m.CreatedAt.IsZero() {
				now := c.Now().Local()
				nextDay := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
				// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
				c.After(nextDay.Sub(now))
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(i18n.MessageTime(a.state.Settings.General.Language, m.CreatedAt, now)).Key("user-message-date:"+m.ID).
					Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.SingleLine(true))
			}
			if contracts.MessageText(m) != "" {
				transcriptCopyButton(m)
			}
			a.userMessageEditButton(m)
		})
		a.localSendActions(m)
	})
}

func (a *App) userMessageBubble(m contracts.Message) bool {
	c := ui.Current()
	bubble := s.Hex("#000000").Alpha(.04)
	if a.palette.Dark {
		bubble = s.Hex("#ffffff").Alpha(.08)
	}
	hovered := false
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
		// TODO(mygo 1.0): .Background(bubble) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		root := ui.Column().Style(s.MaxWidth(s.Percent(80)), s.Padding(10, 16), s.Radius(16), s.Background(bubble), s.Gap(8))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		hovered = root.Hovered()
		root.Children(func() {
			for _, b := range m.Blocks {
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				c.Key(b.ID)
				if b.Text != "" {
					foldable := strings.Count(b.Text, "\n") >= 5 || utf8.RuneCountInString(b.Text) > 400
					expanded := a.expanded["user:"+m.ID]
					body := ui.Column().Style(s.Overflow(s.Clip))
					if foldable && !expanded {
						// TODO(mygo 1.0): .MaxHeight is an attribute now: put s.MaxHeight(…) in the element's Style, given a signal or a function of the state
						body.MaxHeight(110)
					}
					body.Children(func() {
						markdown.View(linktarget.NormalizeMarkdown(b.Text), a.transcriptOptions(m.SessionID, true))
					})
					if foldable {
						name, label := "alt-arrow-down", "Expand message"
						if expanded {
							name, label = "alt-arrow-up", "Collapse message"
						}
						disclosureIconButton(name, tr(label)).OnClick(func() { a.expanded["user:"+m.ID] = !a.expanded["user:"+m.ID] })
					}
				}
				if b.Attachment != nil {
					if strings.HasPrefix(b.Attachment.MIME, "image/") {
						a.imageAttachment(*b.Attachment)
					} else {
						a.attachmentChip(*b.Attachment, false)
					}
				}
				if b.Annotation != nil {
					item := *b.Annotation
					textButton(a.annotationLabel(item.Index)).OnClick(func() { a.workspace.FocusAnnotation(item.Index) })
				}
			}
		})
	})
	return hovered
}

func (a *App) composerView(hero bool) {
	width := float32(a.state.Settings.Appearance.TranscriptWidth)
	if width <= 0 {
		width = 736
	}
	reserve, _ := a.infoVisibility()
	frame := a.composerFrame
	heroWidth := composerOuterWidth(a.chatWidth-reserve, width, true)
	threadWidth := composerOuterWidth(a.chatWidth-reserve, width, false)
	outerWidth := heroWidth + (threadWidth-heroWidth)*frame.Amount
	// TODO(mygo 1.0): .Padding(reserve) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Key("main-composer").Style(s.Width(s.Fill), s.Padding(0, reserve, 0, 0), s.Justify(s.Center)).Children(func() {
		// TODO(mygo 1.0): .MaxWidth(outerWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		block := ui.Column().Key("main-composer-block").Style(s.Width(s.Fill), s.MaxWidth(outerWidth), s.Padding(0, 16, 16, 16))
		block.Children(func() {
			a.remoteConnectionStatus()
			a.queueRows(a.sessionID)
			if a.questionComposer(a.sessionID, "main:"+a.sessionID) {
				return
			}
			if frame.Selectors > .001 {
				a.composerGreeting(frame.Selectors)
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if selectors := frame.Selectors; selectors > .001 {
				// The blank canvas's target selectors leave before the pill
				// travels; keeping them in one clipped container lets their
				// height collapse with their opacity instead of jumping.
				// TODO(mygo 1.0): .Height(20 * selectors) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Margin(8 * selectors) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Key("composer-selectors").Style(s.Width(s.Fill), s.Height(20*selectors), s.Margin(0, 0, 8*selectors, 0), s.Overflow(s.Clip)).Children(func() {
					// TODO(mygo 1.0): .Opacity(selectors) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Opacity(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(s.Width(s.Fill), s.Height(20), s.Padding(0, 10), s.Justify(s.End), s.Gap(8), s.Opacity(selectors)).Children(func() {
						a.projectPicker()
						a.devicePicker()
					})
				})
			}
			running := a.currentSession().Status == contracts.Working
			// One source for the button, the key and the inline hint: the
			// reason the send path itself would refuse this draft.
			reason := a.sendBlockReason()
			canSend := reason == "" && composerHasContent(a.draft, len(a.attachments)+len(a.annotations))
			// The reference's SendButtonMode: Stop only with an empty
			// composer; typing during a run sends by the setting.
			mode := composerSend
			switch {
			case running && !canSend:
				mode = composerStop
			case running && a.activeTurnSend() == "queue":
				mode = composerQueue
			case running:
				mode = composerSteer
			}
			a.composerAttachedPanels(a.currentSession(), "main")
			// A stop request already sent is reflected in the button itself, so
			// a second press cannot ask for the same stop again.
			stopLabel := "Stop response"
			if a.sessionRunStopping(a.sessionID) {
				stopLabel = tr("Stopping…")
			}
			a.nativeComposerSurface(composerSurfaceProps{
				draft: &a.draft, input: &a.composer, surface: &a.composerSurface, controls: a.centralControls(),
				inputLabel: "Message", attachLabel: "Attach files", sendLabel: "Send message", stopLabel: stopLabel,
				steerLabel: "Steer the running response", queueLabel: "Queue for the next turn", sendMode: mode,
				running:        running,
				sending:        a.pendingSendInFlight(),
				stopWithEscape: a.state.Settings.General.StopWithEscape,
				canSend:        canSend,
				hero:           hero,
				handoff:        a.composerHandoff,
				widthHint:      max(0, outerWidth-32),
				// The key refuses with the same reason the button shows as
				// disabled, so a blocked Enter explains itself below the pill.
				sendBlockReason: reason,
				renderStaged: func() {
					ui.Show(func() bool {
						a.annotationUpdates().Get()
						return len(a.attachments) > 0 || len(a.annotations) > 0
					}, func() {
						ui.Row().Style(s.Wrap(true), s.Padding(12, 16, 0, 16), s.Gap(6)).Children(func() {
							a.annotationChips()
							for _, attachment := range a.attachments {
								a.attachmentChip(attachment, true)
							}
						})
					})
				},
				onSend: a.send, onStop: func() { a.dispatch(contracts.Command{Kind: "message.stop", SessionID: a.sessionID}) },
				onChooseAttach: a.chooseAttachments, onPaste: a.pasteAttachments,
				onFilesDrop: func(paths []string) { a.importAttachments(contracts.AttachmentImportRequest{Paths: paths}) },
				onMention:   func(file workbench.FileDrag) { a.draft += " @" + file.Path },
			})
			// The blocked send says why under the pill and above the footer.
			// It collapses again the frame the reason is gone.
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if hint := a.sendBlockedHint(&a.prompt, reason); hint != "" {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr(hint)).Key("composer-send-hint").Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.Margin(6, 2, 0, 14), s.SingleLine(true))
			}
			ui.Box().Style(s.Height(8), s.NoShrink(true))
			ui.Row().Key("composer-footer").Style(s.Width(s.Fill), s.Height(composerFooterHeight), s.Margin(0, 0, -8, 0), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center)).Children(func() { a.composerFooterGit() })
				a.conversationMetricsView(a.sessionID)
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if footer := frame.Footer; footer > .001 {
					// TODO(mygo 1.0): .Opacity(footer) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Opacity(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(s.NoShrink(true), s.Padding(0, 10, 0, 4), s.Opacity(footer)).Children(func() { a.composerUsage(a.currentSession(), &a.footerUsage, false) })
				}
			})
		})
	})
}

// sendBlockReason names why the send path would refuse this draft, in the same
// order send() checks them. An empty draft is not a refusal worth explaining:
// there is nothing to send.
func (a *App) sendBlockReason() string {
	switch {
	case a.pendingNew:
		return "Entering a name for the new session."
	case a.attachmentImports[a.attachmentScope()] > 0:
		return "Finish importing the attachment before sending."
	case a.composerFooterGitBusy():
		return "Wait for the running save to finish."
	case a.modelID == "":
		return "Choose a model before sending."
	case a.sessionID == "" && a.modelNoAgents():
		return "Open a conversation before sending."
	case !composerHasContent(a.draft, len(a.attachments)+len(a.annotations)):
		return ""
	}
	return ""
}

func (a *App) projectPicker() {
	// TODO(mygo 1.0): controlComposerTargetGroup no longer takes a context: give the key to the element it makes with .Key
	group := controlComposerTargetGroup()
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	clearable := !a.projectMenuSignal().Get() && a.sessionID == "" && !a.pendingNew && a.projectID != "" && (group.Hovered() || group.FocusWithin())
	group.Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if clearable {
			// TODO(mygo 1.0): controlComposerTargetClear no longer takes a context: give the key to the element it makes with .Key
			controlComposerTargetClear(tr("Don't work in a project")).OnClick(a.clearComposerProject)
		} else {
			// TODO(mygo 1.0): .Size(design.Controls().ComposerTargetIconSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Key("composer-project-folder").Style(s.Width(design.Controls().ComposerTargetIconSize), s.Height(design.Controls().ComposerTargetIconSize)).
				Children(func() { icon("folder", design.Controls().ComposerTargetIconSize) })
		}
		// TODO(mygo 1.0): controlComposerTargetPicker no longer takes a context: give the key to the element it makes with .Key
		b := controlComposerTargetPicker(tr("Select project") + ": " + a.projectLabel()).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(a.projectLabel()).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			icon("alt-arrow-down", 10)
		})
		b.OnClick(a.toggleProjectMenu)
	})
	a.projectPopover(group)
}
func (a *App) devicePicker() {
	a.reconcileComposerCloudDevice()
	b := ui.ButtonBase().Key("composer-device-picker").Style(s.Padding(3, 4), s.Radius(5), s.Gap(5)).Label(tr("Select device")).Children(func() {
		icon("monitor", 12)
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(a.deviceLabel()).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
		icon("alt-arrow-down", 10)
	})
	b.PopoverMenuButton(func(menu *ui.Menu) {
		for _, device := range a.state.Devices {
			if footerCloudDevice(device.ID) {
				continue
			}
			menu.Item(device.Name).ID("device:" + device.ID).Checked(a.deviceID == device.ID).OnClick(func() {
				a.pickComposerDevice(device.ID)
			})
		}
		if project, found := a.footerGitProject(); found && footerCloudRepositoryAvailable(a.state, project) {
			menu.Item(tr("Cloud")).ID("device:cloud").Checked(footerCloudDevice(a.deviceID)).OnClick(func() {
				a.pickComposerDevice(a.composerCloudDeviceID())
			})
		}
	}, ui.PopoverMenuButtonOptions{Open: &a.deviceMenu})
}
func (a *App) attachmentChip(item contracts.Attachment, removable bool) {
	var remove func()
	if removable {
		remove = func() {
			for i, x := range a.attachments {
				if x.ID == item.ID {
					a.attachments = append(a.attachments[:i], a.attachments[i+1:]...)
					a.releaseAttachments([]contracts.Attachment{item})
					break
				}
			}
		}
	}
	a.attachmentChipWithRemove(item, remove)
}

func (a *App) attachmentChipWithRemove(item contracts.Attachment, remove func()) {
	// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Key(item.ID).Style(s.Padding(6, 8), s.Radius(8), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Gap(6), s.Align(s.Center)).Children(func() {
		image := media{}
		if strings.HasPrefix(item.MIME, "image/") {
			image = a.attachmentMedia(item.AssetRef)
		}
		if strings.HasPrefix(item.MIME, "image/") && (image.bitmap != nil || image.svg != nil) {
			ui.ButtonBase().Key("attachment-preview").Label(tr("Open ") + item.Name).OnClick(func() {
				a.openImage(item.AssetRef)
			}).Children(func() { drawMedia(image, 24, 24).Style(s.Radius(4)) })
		} else {
			icon("document", 14)
		}
		name := ui.Text(item.Name).Style(s.FontSize(design.TextSize(design.TextSmall)), s.SingleLine(true)).TruncateMiddle()
		name.TooltipTruncated()
		if item.Status == "uploading" || item.Status == "transferring" {
			ui.Spinner().Style(s.Width(12), s.Height(12))
		}
		if remove != nil {
			chipDismissButton(tr("Remove ") + item.Name).OnClick(remove)
		}
	})
}
