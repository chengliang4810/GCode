package desktop

import (
	"strings"
	"time"
	"unicode/utf8"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"
	"gcode/internal/linktarget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

const (
	composerBottomInset      = float32(24)
	transcriptListTopPadding = float32(28)
)

func (a *App) chatView(view paneFrame) {
	active := func() bool {
		return view.split == nil || a.paneIsActive(view.split.ID) && a.activeSessionSignal().Get() == view.session
	}
	find := a.findVisibility()
	ui.Show(func() bool { return active() && !find.Get() }, func() {
		// Escape cancels a live pane drag before it is a request to stop the
		// run: a drag that crossed a limit must be undoable without asking the
		// engine to end a turn the user never meant to touch.
		ui.Shortcut(0, ui.KeyEscape, func() {
			if a.cancelPaneDrag() {
				return
			}
			if a.composer.focused {
				return
			}
			for _, side := range a.sideComposers {
				if side.Input.focused {
					return
				}
			}
			if a.state.Settings.General.StopWithEscape {
				a.stopRun()
			}
		})
	})
	sessionID := view.session
	projection := a.transcriptProjectionFor(view.cache, sessionID)
	reserve := func() float32 { return a.paneReserve(view.width()) }

	dockTarget := func() bool { return true }
	frame := func() composerDockFrame { return a.composerFrame }
	if view.split == nil {
		dockTarget, frame = a.chatDock()
	}
	prefix := ""
	if view.split != nil {
		prefix = "pane:" + view.session + ":"
	}
	root := ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.Align(s.Stretch), s.Overflow(s.Clip))
	if view.split == nil {
		a.acknowledgeConversationPress(root)
		a.paintConversationBackground(root, func() float32 { return 1 - frame().Dissolve })
	} else {
		root.OnClick(func() { a.focusConversation(view.split.ID) })
	}
	// The scroll and the projected rows belong to the leaf (section 10): two
	// conversations never move, follow or evict each other's position.
	scroll := view.scroll
	root.DrawOver(func(_ *ui.Painter, bounds ui.Rect) {
		if active() {
			a.conversationViewport = bounds
		}
	})
	root.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Dynamic(func() s.Attr { return s.Padding(0, reserve(), 0, 0) })).Children(func() {
			ui.Show(func() bool { return active() && find.Get() }, func() { a.conversationFindBar(projection.Get) })
		})
		showRail := ui.NewSignal(false).OwnedWrite()
		transcript := ui.Column().Key(prefix+"chat-transcript").Style(s.Grow(1), s.Basis(0), s.Width(s.Fill), s.MinHeight(0))
		if view.split != nil {
			a.observePaneClick(transcript, *view.split)
		}
		transcript.Children(func() {
			space := transcript.Size()
			ui.Show(func() bool {
				return !dockTarget() && space.Get().Height >= 100 && space.Get().Width-reserve() >= 240
			}, func() {
				controlConversationMark(reserve)
			})
			ui.Show(dockTarget, func() {
				if view.split == nil && len(projection.Peek().messages) == 0 {
					transcript.Style(ui.LiveOpacity(func() float32 { return frame().Transcript }))
				}
				defer a.sessionStorageNotice(sessionID)
				a.renderSessionDetails(sessionID, func(opacity func() float32) {
					showRail.Set(false)
					ui.Spacer().Style(s.Grow(1))
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Opacity(opacity)).Children(func() {
						ui.Spinner().Key(prefix + "conversation-loading").Label(tr("Loading conversation…")).Style(s.TextColor(a.palette.Muted))
					})
					ui.Spacer().Style(s.Grow(1))
				}, func() {
					rows := func() []conversationRow { return projection.Get().rows }
					ui.Watch(func() bool { return len(rows()) > 0 }, func(hasRows, _ bool) { showRail.Set(hasRows) })
					a.chatTranscriptList(view, projection, reserve, prefix+"chat-transcript-list")
					a.conversationWidthGrips(prefix, space.Get, reserve)
				})
			})
		})
		ui.Show(showRail.Get, func() {
			ui.DynamicOn(func() *messageRailTick {
				projection.Get()
				if len(view.cache.rail) == 0 {
					return nil
				}
				return &view.cache.rail[0]
			}, func(*messageRailTick) {
				a.messageRail(view.cache, scroll, root.Size(), prefix)
			})
		})
		// The return button floats over the conversation's tail, above the
		// composer. The zero-height row sits between the transcript column
		// and the composer, so a fold inside the transcript moves nothing
		// here.
		ui.Box().Style(s.Width(s.Fill), s.Height(0), s.NoShrink(true)).Children(func() {
			ui.Show(func() bool {
				return showRail.Get() && !scroll.viewport().atEnd
			}, func() {
				ui.Row().Style(s.Position(s.Absolute), s.Left(0), s.Right(reserve), s.Bottom(design.SpaceMD), s.Justify(s.Center)).Children(func() {
					floatingIconButton("arrow-down", tr("Back to latest")).Key(prefix + "transcript-latest").OnClick(func() {
						if view.split != nil {
							a.focusConversation(view.split.ID)
						}
						scroll.jump(0, 0, true)
					})
				})
			})
		})
		if view.split != nil {
			ui.Show(active, func() {
				a.composerFrame = a.composerDock.snap(true, ui.Current().Now())
				a.composerHandoff = composerHandoff{}
				a.composerView(view, func() bool { return false }, frame)
				ui.Box().Style(s.Height(composerBottomInset))
			}, func() { a.inactivePaneComposer(view) })
			return
		}
		a.composerView(view, func() bool { return !dockTarget() }, frame)
		ui.Spacer().Style(s.Grow(func() float32 {
			// The disappearing header also moves the input during the first few frames.
			// Ease the remaining space so the two movements do not add up to a jump.
			progress := frame().Amount
			return 1 - progress*progress
		}), s.MinHeight(0))
		ui.Box().Style(s.Height(composerBottomInset))
	})
}

func (a *App) chatDock() (func() bool, func() composerDockFrame) {
	c := ui.Current()
	// The blank canvas is the route with no selected session. A send starts
	// the handoff immediately (launchingNewSession) instead of waiting for
	// the host to mint the session, so the composer answers the key at once.
	dockTarget := func() bool {
		a.transcriptUpdates().Get()
		return a.sessionID != "" || a.launchingNewSession || a.hasLocalSend(a.sessionID)
	}
	docked := ui.Untrack(dockTarget)
	reduced := ui.Untrack(a.reduceMotion)
	if !docked && a.composerDock.docked {
		// Navigation reveals a new empty editor, rather than moving the old
		// session's placeholder through its compact insets and controls.
		a.composerDock.snap(false, c.Now())
		a.composerHandoff = composerHandoff{}
	}
	tick := func(now time.Time, docked bool) composerDockFrame {
		frame := a.composerDock.tick(now, docked, reduced)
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
		a.composerFrame = frame
		return frame
	}
	frame := ui.NewSignal(tick(c.Now(), docked))
	loop := ui.OnFrame(func(next ui.Frame) bool {
		current := tick(next.Now, dockTarget())
		frame.Set(current)
		return current.Active
	})
	if !frame.Peek().Active {
		loop.Stop()
	}
	ui.Watch(dockTarget, func(target, _ bool) {
		current := tick(c.Now(), target)
		frame.Set(current)
		if current.Active {
			loop.Start()
		} else {
			loop.Stop()
		}
	})

	return dockTarget, frame.Get
}

func (a *App) chatTranscriptList(view paneFrame, projection *ui.Memo[conversationProjection], reserve func() float32, key string) {
	sessionID, scroll := view.session, view.scroll
	rows := func() []conversationRow { return projection.Get().rows }
	a.prepareTranscriptMarkdown()
	pane := transcriptPane{cache: view.cache, scope: sessionID, session: sessionID, scroll: scroll}
	a.transcriptScope(sessionID, func() {
		// Reserve the card inside the content; the scroll viewport
		// and its scrollbar still reach the conversation pane edge.
		a.transcriptList(scroll, rows, func(i int) {
			current := projection.Peek()
			a.transcriptRowView(pane, current.messages, current.rows, i, transcriptRowLayout{
				width: a.composerTranscriptWidth, padding: 24, viewport: func() float32 { return view.width() - reserve() },
			})
		}).Key(key).
			Style(s.Grow(1), s.Width(s.Fill), s.Gap(0), s.Dynamic(func() s.Attr { return s.Padding(transcriptListTopPadding, reserve(), 24, 0) }))
	})
	if a.splitPanesVisible() {
		ui.Show(func() bool { return len(rows()) == 0 }, func() {
			ui.Column().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(tr("No messages yet")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Faint))
			})
		})
	}
}

func (a *App) acknowledgeConversationPress(root ui.Element) {
	root.ObserveInput(func(event ui.InputEvent) {
		if event.Kind == ui.InputPointerDown && event.Button == 0 && a.sessionID != "" {
			a.markSessionRead(a.sessionID)
		}
	})
}

// userMessage renders a user message's bubble: its blocks, attachments and
// annotations. The bubble shares the transcript's selection scope rather than
// opening its own, so a selection crosses its blocks the way the list's rows
// do.
func (a *App) userMessage(m contracts.Message) {
	c := ui.Current()
	ui.Column().Style(s.Width(s.Fill), s.Align(s.End)).Children(func() {
		ui.Show(func() bool {
			a.transcriptUpdates().Get()
			editor := a.messageEditors[m.SessionID]
			return editor != nil && editor.message == messageEditorID(m)
		}, func() { a.userMessageEditor(m) }, func() { a.userMessageContent(m, c) })
	})
}

func (a *App) userMessageContent(m contracts.Message, c *ui.Context) {
	bubbleHovered := a.userMessageBubble(m)
	actions := ui.Row().Key("user-message-actions:"+m.ID).Style(s.Padding(4, 0, 0, 0), s.Gap(6), s.Align(s.Center))
	hovered := ui.NewSignal(false)
	actions.OnHover(func(over bool) { hovered.Set(over) })
	actions.Style(ui.LiveOpacity(func() float32 {
		return disclosureOpacity(bubbleHovered() || hovered.Get() || actions.FocusWithin())
	}))
	actions.Children(func() {
		if !m.CreatedAt.IsZero() {
			clock := ui.NewSignal(c.Now().Local())
			var cancel func()
			var schedule func()
			schedule = func() {
				now := c.Now().Local()
				next := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
				cancel = c.After(next.Sub(now), func() {
					clock.Set(c.Now().Local())
					schedule()
				})
			}
			schedule()
			ui.OnCleanup(func() { cancel() })
			ui.Text(func() string { return i18n.MessageTime(a.state.Settings.General.Language, m.CreatedAt, clock.Get()) }).Key("user-message-date:"+m.ID).
				Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.SingleLine(true))
		}
		if contracts.MessageText(m) != "" {
			transcriptCopyButton(m)
		}
		a.userMessageEditButton(m)
	})
	a.localSendActions(m)
}

// A clipped bubble only shows a few lines. Keep complete Markdown constructs
// intact and avoid shaping an entire long plain paragraph until expansion.
func foldedUserPreview(text string) string {
	const budget = 2048
	if len(text) <= budget {
		return text
	}
	prefix := text[:budget]
	for len(prefix) > 0 && !utf8.RuneStart(text[len(prefix)]) {
		prefix = prefix[:len(prefix)-1]
	}
	if strings.TrimSpace(prefix) == "" {
		return text
	}
	if strings.ContainsAny(prefix, "\n\r[]<>*_~`|:/\\&") {
		// Keep references that may depend on definitions later in the source.
		// Never cut inside a block or use the prefix's incomplete final block.
		if !strings.Contains(prefix, "\n") || strings.Contains(text, "]:") {
			return text
		}
		doc := parser.Parse(prefix)
		visible := 0
		for i := 1; i < doc.Len(); i = doc.Block(i).Next {
			block := doc.Block(i)
			if visible >= 8 {
				return text[:block.Start]
			}
			switch block.Kind {
			case parser.Paragraph, parser.Heading, parser.List:
				visible++
			}
		}
		return text
	}
	return prefix
}

func (a *App) userMessageBubble(m contracts.Message) func() bool {
	hovered := ui.NewSignal(false)
	expandedKey := "user:" + m.ID
	expanded := ui.NewSignal(a.expanded[expandedKey])
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
		root := designsystem.MessageBubble(a.palette, a.beginMessageArrival(m))
		root.OnHover(func(over bool) { hovered.Set(over) })
		root.Children(func() {
			// Files and pictures come first: what the user attached reads
			// above what they typed, whatever order the stored blocks have.
			for _, b := range m.Blocks {
				if b.Attachment == nil {
					continue
				}
				if strings.HasPrefix(b.Attachment.MIME, "image/") {
					a.imageAttachment(*b.Attachment)
				} else {
					a.attachmentChip(*b.Attachment, false)
				}
			}
			for _, b := range m.Blocks {
				if b.Attachment != nil {
					continue
				}
				if b.Text != "" {
					preview := foldedUserPreview(b.Text)
					foldable := len(b.Text) > 400*utf8.UTFMax || strings.Count(b.Text, "\n") >= 5 || utf8.RuneCountInString(b.Text) > 400
					body := ui.Column().Key(b.ID).Style(s.Overflow(s.Clip))
					if foldable {
						designsystem.FoldMessage(body, expanded)
					}
					body.Children(func() {
						render := func(text string) {
							markdown.View(linktarget.NormalizeMarkdown(text), a.transcriptOptions(m.SessionID, true))
						}
						if len(preview) == len(b.Text) {
							render(b.Text)
							return
						}
						ui.Show(expanded.Get, func() { render(b.Text) }, func() { render(preview) })
					})
					if foldable {
						ui.DynamicOn(expanded.Get, func(open bool) {
							name, label := "alt-arrow-down", "Expand message"
							if open {
								name, label = "alt-arrow-up", "Collapse message"
							}
							disclosureIconButton(name, tr(label)).OnClick(func() {
								expanded.Set(!open)
								a.expanded[expandedKey] = !open
							})
						})
					}
				}
				if b.Annotation != nil {
					item := *b.Annotation
					textButton(a.annotationLabel(item.Index)).OnClick(func() { a.workspace.FocusAnnotation(item.Index) })
				}
			}
		})
	})
	return hovered.Get
}

func (a *App) composerTranscriptWidth() float32 {
	if width := a.conversationWidthPreview().Get(); width > 0 {
		return width
	}
	a.transcriptUpdates().Get()
	width := float32(a.state.Settings.Appearance.TranscriptWidth)
	if width <= 0 {
		return contracts.DefaultTranscriptWidth
	}
	return width
}

func (a *App) composerView(view paneFrame, hero func() bool, frame func() composerDockFrame) {
	sessionID := view.session
	reserve := func() float32 { return a.paneReserve(view.width()) }
	// The composer measures the leaf it belongs to, not the whole conversation
	// column: two leaves never lay their input out at one another's width.
	outerWidth := func() float32 {
		width := a.composerTranscriptWidth()
		panel := view.width() - reserve()
		heroWidth := composerOuterWidth(panel, width, true)
		threadWidth := composerOuterWidth(panel, width, false)
		return heroWidth + (threadWidth-heroWidth)*frame().Amount
	}
	ui.Row().Key("main-composer").Style(s.Width(s.Fill), s.Dynamic(func() s.Attr { return s.Padding(0, reserve(), 0, 0) }), s.Justify(s.Center)).Children(func() {
		block := ui.Column().Key("main-composer-block").Style(s.Width(s.Fill), s.MaxWidth(outerWidth), s.Padding(0, 16, 16, 16))
		block.Children(func() {
			a.remoteConnectionStatus()
			a.queueRows(sessionID)
			a.questionOrMessageComposer(sessionID, "main:"+sessionID, func() {
				selectors := func() float32 { return frame().Selectors }
				ui.Show(func() bool { return selectors() > .001 }, func() {
					ui.Column().Key("composer-selectors").Style(s.Width(s.Fill), s.Height(func() float32 { return 20 * selectors() }),
						s.Dynamic(func() s.Attr { return s.Margin(0, 0, 8*selectors(), 0) }), s.Overflow(s.Clip)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Height(20), s.Padding(0, 10), s.Justify(s.End), s.Gap(8), s.Opacity(selectors)).Children(func() {
							a.projectPicker()
							a.devicePicker()
						})
					})
				})
				running := func() bool {
					a.transcriptUpdates().Get()
					return a.currentSession().Status == contracts.Working
				}
				// One source for the button, the key and the inline hint: the
				// reason the send path itself would refuse this draft.
				reason := func() string {
					a.stagedComposerUpdates().Get()
					a.transcriptUpdates().Get()
					return a.sendBlockReason()
				}
				action := func(hasText bool) (composerSendMode, bool) {
					content := hasText || len(a.attachments)+len(a.annotations) > 0
					ready := reason() == ""
					if !content && contracts.RetryableRunID(a.state, sessionID) != "" {
						return composerResume, ready && !a.pendingSendInFlight()
					}
					return composerMode(running(), content, ready, a.activeTurnSendPreference().Get())
				}
				a.composerAttachedPanels(a.currentSession(), "main")
				controls := a.centralControls()
				// A stop request already sent is reflected in the button itself, so
				// a second press cannot ask for the same stop again.
				a.nativeComposerSurface(composerSurfaceProps{
					draft: &a.draft, input: &a.composer, surface: &a.composerSurface, controls: controls,
					inputLabel: "Message", attachLabel: "Attach files", sendLabel: "Send message", stopLabel: "Stop response",
					action:  action,
					running: running,
					stopping: func() bool {
						a.transcriptUpdates().Get()
						return a.sessionRunStopping(sessionID)
					},
					focusPending: &a.focusComposer,
					sending:      a.pendingSendInFlight(),
					hero:         hero,
					handoff: func() composerHandoff {
						frame()
						return a.composerHandoff
					},
					width: func() float32 { return max(0, outerWidth()-32) },
					// The key refuses with the same reason the button shows as
					// disabled, so a blocked Enter explains itself below the pill.
					sendBlockReason: reason,
					renderStaged: func() {
						ui.Show(func() bool {
							a.stagedComposerUpdates().Get()
							return len(a.attachments) > 0 || len(a.annotations) > 0
						}, func() {
							ui.Row().Style(s.Wrap(true), s.Padding(12, 16, 0, 16), s.Gap(6)).Children(func() {
								a.annotationChips()
								ui.For(func() []contracts.Attachment {
									a.stagedComposerUpdates().Get()
									return a.attachments
								}, func(item contracts.Attachment) string { return item.ID }, func(item contracts.Attachment) {
									a.attachmentChip(item, true)
								})
							})
						})
					},
					onResume: func() { a.resumeTurn(sessionID) }, onSend: a.send, onStop: func() { a.stopSessionRun(sessionID) },
					onChooseAttach: controls.chooseAttachments, onPaste: controls.pasteAttachments,
					onFilesDrop: controls.dropAttachments,
				})
				// The blocked send says why under the pill and above the footer.
				blocked := a.prompt.blockedReason
				ui.Watch(reason, func(current, _ string) {
					if current != blocked.Peek() {
						blocked.Set("")
					}
				})
				ui.Show(func() bool { return blocked.Get() != "" }, func() {
					ui.Text(func() string { return tr(blocked.Get()) }).Key("composer-send-hint").Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.Margin(6, 2, 0, 14), s.SingleLine(true))
				})
				ui.Box().Style(s.Height(8), s.NoShrink(true))
				ui.Row().Key("composer-footer").Style(s.Width(s.Fill), s.Height(composerFooterHeight), s.Margin(0, 0, -8, 0), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center)).Children(func() { a.composerFooterGit() })
					a.conversationMetricsView(sessionID)
					footer := func() float32 { return frame().Footer }
					ui.Show(func() bool { return footer() > .001 }, func() {
						ui.Row().Style(s.NoShrink(true), s.Padding(0, 10, 0, 4), s.Opacity(footer)).Children(func() { a.composerUsage(a.currentSession(), &a.footerUsage, false) })
					})
				})
			})
		})
	})
}

func (a *App) sendBlockReason() string {
	switch {
	case a.pendingNew:
		return "Entering a name for the new session."
	case a.attachmentImports[a.attachmentScope()] > 0:
		return "Finish importing the attachment before sending."
	case a.composerFooterGitBusy():
		return "Wait for the running save to finish."
	case a.selectedModel().ID == "" || a.needsModelSetup():
		return "Choose a model before sending."
	}
	return ""
}

func (a *App) projectPicker() {
	group := controlComposerTargetGroup().Key("composer-project-picker-group").Label(tr("Select project"))
	hovered := ui.NewSignal(false)
	group.OnHover(func(over bool) { hovered.Set(over) })
	clearable := func() bool {
		a.transcriptUpdates().Get()
		return !a.projectMenuSignal().Get() && a.sessionID == "" && !a.pendingNew && a.projectID != "" && (hovered.Get() || group.FocusWithin())
	}
	group.Children(func() {
		ui.DynamicOn(clearable, func(show bool) {
			if show {
				controlComposerTargetClear(tr("Don't work in a project")).Key("composer-project-clear").OnClick(a.clearComposerProject)
			} else {
				ui.Box().Key("composer-project-folder").Style(s.Width(design.Controls().ComposerTargetIconSize), s.Height(design.Controls().ComposerTargetIconSize)).
					Children(func() { icon("folder", design.Controls().ComposerTargetIconSize) })
			}
		})
		project := func() string {
			a.transcriptUpdates().Get()
			return a.projectLabel()
		}
		b := controlComposerTargetPicker(func() string { return a.t("Select project") + ": " + project() }).Key("composer-project-picker").Children(func() {
			ui.Text(project).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			icon("alt-arrow-down", 10)
		})
		b.OnClick(a.toggleProjectMenu)
	})
	a.projectPopover(group)
}
func (a *App) devicePicker() {
	b := ui.ButtonBase().Key("composer-device-picker").Style(s.Padding(3, 4), s.Radius(5), s.Gap(5)).Label(tr("Select device")).Children(func() {
		icon("monitor", 12)
		ui.Text(func() string {
			a.transcriptUpdates().Get()
			return a.deviceLabel()
		}).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
		icon("alt-arrow-down", 10)
	})
	b.PopoverMenuButton(func(menu *ui.Menu) {
		designsystem.Menu(menu)
		for _, device := range a.state.Devices {
			menu.Item(device.Name).ID("device:" + device.ID).Checked(a.deviceID == device.ID).OnClick(func() {
				a.pickComposerDevice(device.ID)
			})
		}
	}, ui.PopoverMenuButtonOptions{Open: a.deviceMenuSignal()})
}
func (a *App) attachmentChip(item contracts.Attachment, removable bool) {
	var remove func()
	if removable {
		remove = func() {
			a.centralControls().removeAttachment(item.ID)
		}
	}
	a.attachmentChipWithRemove(item, remove)
}

func (a *App) attachmentChipWithRemove(item contracts.Attachment, remove func()) {
	row := ui.Row().Key(item.ID)
	if remove != nil {
		row.Style(designsystem.RowExit())
	}
	row.Style(s.Padding(6, 8), s.Radius(8), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Gap(6), s.Align(s.Center)).Children(func() {
		if strings.HasPrefix(item.MIME, "image/") {
			// The same chip in the composer and in a sent message shows the
			// picture itself, small and openable, once its media has loaded.
			ui.Dynamic(func() {
				a.mediaUpdates().Get()
				image, _ := a.attachmentMediaFor(item.AssetRef)
				ui.ButtonBase().Key("attachment-preview:" + item.ID).Label(tr("Open ") + item.Name).OnClick(func() {
					a.openImage(item.AssetRef)
				}).Children(func() {
					if image.source() != nil {
						drawMedia(image, 24, 24).Style(s.Radius(4))
					} else {
						ui.Box().Style(s.Width(24), s.Height(24), s.Radius(4), s.Background(a.activityInk(.05)))
					}
				})
			})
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

func (a *App) resumeTurn(sessionID string) {
	if runID := contracts.RetryableRunID(a.state, sessionID); a.state.HasSessionModel(sessionID) && runID != "" {
		a.dispatch(contracts.RetryMessage{SessionID: sessionID, RunID: runID})
	}
}
