package desktop

import (
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/worklayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"strings"
)

// composerSendMode is what the action button does this frame, as the
// reference's SendButtonMode: Stop only with an empty composer, and a send
// during a run steers or queues as the setting says.
type composerSendMode uint8

const (
	composerSend composerSendMode = iota
	composerSteer
	composerQueue
	composerStop
	composerResume
)

type composerInputState struct {
	focused      bool
	bounds       ui.Rect
	focusRequest *ui.Signal[uint64]
	focusApplied uint64
}

func (s *composerInputState) focusRequests() *ui.Signal[uint64] {
	if s.focusRequest == nil {
		s.focusRequest = ui.NewSignal(uint64(0))
	}
	return s.focusRequest
}

func (s *composerInputState) requestFocus() {
	s.focusRequests().Update(func(request uint64) uint64 { return request + 1 })
}

type composerSurfaceProps struct {
	keyPrefix                                     string
	draft                                         *string
	input                                         *composerInputState
	surface                                       *ui.Rect
	controls                                      *composerController
	inputLabel, attachLabel, sendLabel, stopLabel string
	action                                        func(bool) (composerSendMode, bool)
	running                                       func() bool
	stopping                                      func() bool
	autofocus                                     bool
	inputDisabled                                 func() bool
	// sendBlockReason is the i18n key for why a send cannot go through this
	// frame; empty when the composer can send or has nothing to say.
	sendBlockReason func() string
	hero            func() bool
	editing         bool
	// handoff carries the blank-canvas route the composer is leaving while
	// its dock clock runs; zero Amount means the pill is at rest.
	handoff                          func() composerHandoff
	width                            func() float32
	renderStaged                     func()
	onSend                           func(text, delivery string) bool
	onStop, onChooseAttach, onResume func()
	onPaste                          func(ui.Clipboard) bool
	onFilesDrop                      func([]string)
	// sending is a message the app already accepted and is still delivering:
	// the button spins instead of only turning grey.
	sending      bool
	focusPending *bool
}

func (p composerSurfaceProps) isRunning() bool {
	return p.running != nil && p.running()
}

func (a *App) nativeComposerSurface(p composerSurfaceProps) {
	c := ui.Current()
	prompt := a.preparePromptEditor(p)
	hero := func() bool { return p.hero != nil && p.hero() }
	radius := func() float32 { return design.ComposerRadius(hero()) }
	composer := ui.Column().Key("native-composer").Style(s.Width(s.Fill), s.NoShrink(true), s.Radius(radius))
	preedit := ui.NewSignal(prompt.preedit)
	controlSize := ui.NewSignal(ui.Size{})
	// Element.Size reports the previous frame. A pane knows its width before
	// layout, so it can wrap the draft in the same drag frame.
	surfaceWidth := p.width
	if surfaceWidth == nil {
		size := composer.Size()
		surfaceWidth = func() float32 { return size.Get().Width }
	}
	layout := composerLayoutState{}
	metrics := ui.NewSignal(composerSurfaceMetrics{})
	font := ui.Font{Family: design.Font(a.state.Settings.Appearance.Font), Size: design.TextSize(design.TextBase)}
	lineHeight := font.Size * 1.625
	controlHeight := composerControlHeight()
	compactHeight := max(composerCompactHeight-2, lineHeight, controlHeight+8)
	compactPaddingY := max(0, (compactHeight-lineHeight)/2)
	actionSpace := max(composerActionsHeight, controlHeight+8)
	handoff := func() composerHandoff {
		if p.handoff != nil {
			return p.handoff()
		}
		return composerHandoff{}
	}
	morphing := func(from composerHandoff) bool { return from.Amount > 0 && from.Height > 0 }
	morph := func() bool { return morphing(handoff()) }
	shaping := s.Of(s.Font(font.Family), s.FontSize(font.Size), s.FixedLineHeight(lineHeight))
	clock := ui.NewSignal(uint64(0))
	var cancelSettle func()
	ui.OnCleanup(func() {
		if cancelSettle != nil {
			cancelSettle()
		}
		if p.surface != nil {
			*p.surface = ui.Rect{}
		}
	})
	type measurementInput struct {
		tick, version       uint64
		composition         string
		width, controlWidth float32
		hero                bool
		handoff             composerHandoff
	}
	ui.Watch(func() measurementInput {
		return measurementInput{
			tick: clock.Get(), version: prompt.doc.Version(), composition: preedit.Get(),
			width: surfaceWidth(), controlWidth: controlSize.Get().Width,
			hero: hero(), handoff: handoff(),
		}
	}, func(input, _ measurementInput) {
		width := input.width
		if width <= 0 {
			width = contracts.DefaultTranscriptWidth
		}
		controlWidth := input.controlWidth
		if controlWidth <= 0 && !p.editing {
			controlWidth = min(width*.45, 300)
		}
		controlWidth = min(controlWidth, width*.45)
		display := prompt.displayText()
		spans := promptMeasureSpans(prompt, display)
		textWidth := c.ShapeRichText(spans, shaping, 0).Width
		expanded, settle := layout.update(c.Now(), textWidth, composerCompactCapacity(width, controlWidth), composerHasNewline(display))
		heroMode := input.hero
		expanded = expanded || heroMode
		inputFloor := float32(60)
		if heroMode {
			inputFloor = 76
		}
		inputFloor = max(inputFloor, lineHeight+20)
		if cancelSettle != nil {
			cancelSettle()
			cancelSettle = nil
		}
		if settle > 0 {
			cancelSettle = c.After(settle, func() { clock.Update(func(tick uint64) uint64 { return tick + 1 }) })
		}
		content := c.ShapeRichText(spans, shaping, max(1, width-32))
		next := composerSurfaceMetrics{
			width: width, controls: controlWidth, expanded: expanded, natural: compactHeight + 2,
			inputHeight: min(260, max(inputFloor, content.Height+20)),
			inset:       8, actionBottom: 8, padding: [4]float32{compactPaddingY, 8, compactPaddingY, 8},
		}
		if expanded {
			next.natural = next.inputHeight + actionSpace + 2
			next.inset = 12
			next.padding = [4]float32{16, 16, 4, 16}
		}
		if from := input.handoff; morphing(from) {
			next.morph = composerMorphGeometryOf(
				composerRouteStyle{hero: heroMode, expanded: expanded},
				composerRouteStyle{hero: from.Hero, expanded: from.Expanded, height: from.Height},
				from.Amount, next.natural, compactPaddingY, controlWidth,
			)
			next.inset, next.actionBottom = next.morph.inset, next.morph.actionBottom
			next.padding = next.morph.content
		}
		metrics.Set(next)
		if p.keyPrefix == "" {
			a.composerExpanded = expanded
			a.composerPillHeight = max(next.natural, a.composerPillBox.H)
		}
	})
	composer = a.frostedComposer(composer, radius)
	composer.Style(s.Dynamic(func() s.Attr {
		from := handoff()
		if !morphing(from) {
			return s.Of(s.Radius(radius()), s.Height(s.Auto))
		}
		geometry := metrics.Get().morph
		return s.Of(s.Radius(geometry.radius), s.Height(geometry.height), s.Overflow(s.Clip))
	}))
	composer.DrawOver(func(_ *ui.Painter, bounds ui.Rect) {
		if p.surface != nil {
			*p.surface = bounds
		}
		if p.keyPrefix == "" {
			a.composerPillBox = composer.LayoutBounds()
			a.composerPillHeight = max(metrics.Peek().natural, a.composerPillBox.H)
		}
	})
	var input ui.Element
	composer.Children(func() {
		if p.renderStaged != nil {
			p.renderStaged()
		}
		// Both modes retain this body and the same keyed input. Only positions
		// change, preserving the native editor's IME, undo, focus and selection.
		body := ui.Column().Key("body").Style(s.Width(s.Fill), s.NoShrink(true))
		body.Style(s.Dynamic(func() s.Attr {
			if morph() {
				return s.Height(max(0, metrics.Get().morph.height-2))
			}
			if !metrics.Get().expanded {
				return s.Height(compactHeight)
			}
			return s.Height(s.Auto)
		}))
		body.Children(func() {
			services := c.Clipboard()
			options := richtext.EditorOptions{
				Label: tr(p.inputLabel), Font: font.Family,
				FontSize: font.Size, LineHeight: 1.625, NoMarkdown: true,
				Theme: &richtext.Theme{Text: a.palette.Text, Muted: a.palette.Faint},
			}
			options.OnCommand = func(name string) bool {
				if name != "paste" && name != "pasteAndMatchStyle" {
					return false
				}
				if p.onPaste != nil && p.onPaste(services) {
					return true
				}
				text := services.Text()
				if chromeInvitation.MatchString(text) {
					a.notification(toastWarning, "Paste the one-time code in the Chrome extension only.")
					return true
				}
				for _, part := range contracts.ParsePrompt(text) {
					if part.Reference != nil {
						prompt.doc.Insert(a.promptText(text))
						return true
					}
				}
				return false
			}

			options.OnKey = func(key ui.Key, mods ui.Modifiers) bool {
				return a.promptKey(p, prompt, key, mods)
			}
			input = richtext.EditorBase(prompt.doc, options).Key(p.keyPrefix + "input").Style(s.MinWidth(0)).FocusRing(false).KeepScrollbars(true)
			if p.inputDisabled != nil {
				input.Disabled(p.inputDisabled)
			}
			input.Style(s.Dynamic(func() s.Attr {
				g := metrics.Get()
				switch {
				case morph():
					box := g.morph
					return s.Of(s.Position(s.Absolute), s.Top(0), s.Left(box.left), s.Right(box.right), s.Height(box.input),
						s.Padding(box.padding[0], box.padding[1], box.padding[2], box.padding[3]), s.Shrink(0))
				case g.expanded:
					return s.Of(s.Position(s.Relative), s.Width(s.Fill), s.Height(g.inputHeight), s.Padding(16, 16, 4, 16), s.Shrink(0))
				default:
					return s.Of(s.Position(s.Absolute), s.Top(0), s.Left(36), s.Right(44+g.controls),
						s.Height(compactHeight), s.Padding(compactPaddingY, 8))
				}
			}))
			input.ObserveInput(func(event ui.InputEvent) {
				switch event.Kind {
				case ui.InputCompose:
					prompt.preedit = event.Text
					preedit.Set(event.Text)
				case ui.InputText:
					prompt.preedit = ""
					preedit.Set("")
				}
			})
			ui.Effect(func() {
				prompt.doc.Version()
				prompt.doc.Selection()
				preedit.Get()
				focused := input.FocusWithin()
				ui.Untrack(func() struct{} {
					if !focused {
						prompt.preedit = ""
					}
					a.promptInput(focused, p, prompt)
					return struct{}{}
				})
			})
			requests := p.input.focusRequests()
			if p.autofocus || requests.Peek() != p.input.focusApplied || p.focusPending != nil && *p.focusPending {
				input.AutoFocus()
				p.input.focusApplied = requests.Peek()
				if p.focusPending != nil {
					*p.focusPending = false
				}
			}
			ui.Watch(requests.Get, func(request, _ uint64) {
				if request != p.input.focusApplied {
					p.input.focusApplied = request
					input.Focus()
				}
			})
			ui.Watch(input.Focused, func(focused, _ bool) {
				p.input.focused = focused
				if focused && p.controls.pane != "" {
					a.focusComposer = true
					a.activatePane(p.controls.pane)
				}
			})
			a.promptReferencePreview(input, prompt)
			input.DrawOver(func(_ *ui.Painter, bounds ui.Rect) { p.input.bounds = bounds })
			defaultPlaceholder := tr("Do anything…")
			ui.Text(func() string {
				prompt.doc.Version()
				composing := preedit.Get() != ""
				if prompt.doc.Text().Len() != 0 || composing {
					return ""
				}
				if input.Focused() {
					if hint := a.nextPrompt(p, prompt); hint != "" {
						return "Tab  ·  " + hint
					}
				}
				return defaultPlaceholder
			}).Style(shaping, s.TextColor(a.palette.Faint), s.SingleLine(true), s.Dynamic(func() s.Attr {
				g := metrics.Get()
				if morph() {
					box := g.morph
					return s.Of(s.Position(s.Absolute), s.Left(box.left+g.padding[3]), s.Right(box.right+g.padding[1]), s.Top(g.padding[0]))
				}
				if g.expanded {
					return s.Of(s.Position(s.Absolute), s.Left(g.padding[3]), s.Right(g.padding[1]), s.Top(g.padding[0]))
				}
				return s.Of(s.Position(s.Absolute), s.Left(36+g.padding[3]), s.Right(44+g.controls+g.padding[1]), s.Top(g.padding[0]))
			}))
			ui.OnCleanup(func() {
				p.input.focused = false
				p.input.bounds = ui.Rect{}
			})
			ui.Box().Key("action-space").Style(s.Height(func() float32 {
				if !morph() && metrics.Get().expanded {
					return actionSpace
				}
				return 0
			}), s.NoShrink(true))
			attach := ui.ButtonBase().Key(p.keyPrefix+"attach").Style(s.Position(s.Absolute), s.Left(func() float32 { return metrics.Get().inset }), s.Bottom(func() float32 { return metrics.Get().actionBottom + 2 }), s.Width(28), s.Height(28), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.TextColor(a.palette.Muted)).Label(tr(p.attachLabel)).Tooltip(tr(p.attachLabel))
			attach.Style(designsystem.ControlFeedback(), s.Hover(s.Background(a.palette.Hover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
			attach.Children(func() { icon("paperclip", 18) }).OnClick(p.onChooseAttach)
			controls := ui.Row().Key("controls").Style(s.Position(s.Absolute),
				s.Right(func() float32 { return metrics.Get().inset + 28 + 8 }),
				s.Bottom(func() float32 { return metrics.Get().actionBottom }),
				s.Width(func() float32 { return min(composerControlRailWidth(), metrics.Get().width*.45) }),
				s.Height(controlHeight), s.MinWidth(0), s.Gap(4), s.Align(s.Center), s.Justify(s.End))
			ui.Watch(controls.Size().Get, func(sz, _ ui.Size) { controlSize.Set(sz) })
			controls.Children(func() {
				if !p.editing {
					tokens := design.ComposerTrigger()
					ui.Box().Style(s.Width(tokens.ModelSlotWidth), s.MinWidth(0), s.Shrink(1)).Children(func() {
						p.controls.modelTrigger().Style(s.Width(s.Fill), s.MaxWidth(s.Fill))
					})
					ui.Box().Style(s.Width(tokens.ReasoningSlotWidth), s.MinWidth(0), s.Shrink(1)).Children(func() {
						p.controls.reasoningTrigger()
					})
					ui.Box().Style(s.Width(tokens.DictationSlotWidth), s.MinWidth(0), s.Shrink(1)).Children(func() {
						a.dictationButton(p, prompt)
					})
				}
			})
			type actionState struct {
				mode     composerSendMode
				enabled  bool
				stopping bool
			}
			ui.DynamicOn(func() actionState {
				if p.action == nil {
					return actionState{}
				}
				prompt.doc.Version()
				mode, enabled := p.action(composerHasContent(promptCanonical(prompt.doc.Text()), 0))
				return actionState{mode, enabled, mode == composerStop && p.stopping != nil && p.stopping()}
			}, func(state actionState) {
				mode, canSend := state.mode, state.enabled
				if mode == composerStop {
					label := p.stopLabel
					if state.stopping {
						label = "Stopping…"
					}
					a.controlStopButton(tr(label)).Key(p.keyPrefix+"send").Style(s.Position(s.Absolute), s.Right(func() float32 { return metrics.Get().inset }), s.Bottom(func() float32 { return metrics.Get().actionBottom + 2 })).Disabled(state.stopping).OnClick(p.onStop)
					return
				}
				label, glyph := p.sendLabel, "arrow-up"
				switch mode {
				case composerResume:
					label, glyph = "Continue execution", "action-play"
				case composerSteer:
					label = "Steer the running response"
				case composerQueue:
					label = "Queue for the next turn"
				}
				colors := composerActionInk(a, mode)
				button := ui.ButtonBase().Group().Key(p.keyPrefix+"send").Style(s.Position(s.Absolute), s.Right(func() float32 { return metrics.Get().inset }), s.Bottom(func() float32 { return metrics.Get().actionBottom + 2 }), s.Width(28), s.Height(28), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.Background(colors.tint), s.TextColor(colors.ink)).Label(tr(label)).Tooltip(tr(label))
				button.Style(designsystem.ControlFeedback(), s.Hover(s.Background(s.Palette.AccentHover)), s.Pressed(s.Background(s.Palette.AccentPressed)))
				button.Children(func() {
					// Show the send in flight inside the button.
					if p.sending {
						ui.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(colors.ink))
					} else {
						designsystem.ComposerActionGlyph(a.reduceMotion(), func() { icon(glyph, 14) })
					}
				})
				send := func(delivery string) {
					p.submit(promptCanonical(prompt.doc.Text()), delivery)
				}
				button.Disabled(!canSend).OnClick(func() { send("") })
				if canSend && (mode == composerSteer || mode == composerQueue) {
					button.ContextMenu(func(menu *ui.Menu) {
						designsystem.Menu(menu)
						menu.Item(tr("Steer the running response")).ID(contracts.DeliverySteer).OnClick(func() { send(contracts.DeliverySteer) })
						menu.Item(tr("Queue for the next turn")).ID(contracts.DeliveryFollowUp).OnClick(func() { send(contracts.DeliveryFollowUp) })
					})
				}
			})
		})
	})
	composer.Children(func() {
		ui.DynamicOn(func() string {
			prompt.menuRevision.Get()
			h := prompt.history
			if h.next == 0 {
				return ""
			}
			return tr("History %d/%d · Esc", len(h.entries)-h.next+1, len(h.entries))
		}, func(label string) {
			if label != "" {
				controlResourceBadge(label).Key(p.keyPrefix+"prompt-history").PassThrough(true).Style(s.Position(s.Absolute), s.Right(8), s.Bottom(s.Percent(100)))
			}
		})
	})
	a.promptPanel(composer, p, prompt, func() { input.Focus() })
	// Highlight the receiving editor even if the referenced chip is scrolled out of view.
	composer.Style(s.Dynamic(func() s.Attr {
		a.promptFlashSignal().Get()
		if !p.editing && a.promptFlash.markdown != "" && a.promptFlash.session == p.controls.sessionID {
			return s.BorderColor(a.palette.Accent)
		}
		return s.Of()
	}))
	if p.onFilesDrop != nil {
		over := ui.NewSignal(false)
		composer.OnFileDrop(p.onFilesDrop).OnFileDragOver(over.Set).Style(s.Dynamic(func() s.Attr {
			if over.Get() {
				return s.Of(s.BorderWidth(1), s.BorderColor(a.palette.Accent))
			}
			return s.Of()
		}))
	}
	if !p.editing && p.controls.side == nil {
		pane := a.paneSessionLeafID(p.controls.sessionID)
		if p.controls.sessionID == "" {
			pane = canvasPane
		}
		if leaf, ok := leafOf(a.paneShownTree(a.paneRegion().tree), pane); ok {
			a.bindConversationDrop(composer, leaf, func(ui.Point) worklayout.Zone { return worklayout.ZoneCenter })
			a.composerDragFeedback(composer, leaf.ID, p)

		}
	}
}

type composerSurfaceMetrics struct {
	width, controls, inputHeight, natural float32
	inset, actionBottom                   float32
	expanded                              bool
	padding                               [4]float32
	morph                                 composerMorphGeometry
}

func composerMode(running, content, ready bool, behavior string) (composerSendMode, bool) {
	switch {
	case !running:
		return composerSend, content && ready
	case !content:
		return composerStop, true
	case behavior == contracts.DeliveryFollowUp:
		return composerQueue, ready
	default:
		return composerSteer, ready
	}
}

func composerHasContent(draft string, staged int) bool {
	return strings.TrimSpace(draft) != "" || staged > 0
}

// pendingSendInFlight reports a primary send the app accepted and has not yet
// seen acknowledged: the composer button spins for it rather than only
// greying out, so a click that landed is visibly answered.
func (a *App) pendingSendInFlight() bool {
	if a.sessionID == "" {
		return false
	}
	pending, ok := a.pendingSends[a.sessionID]
	return ok && !pending.Queued
}

// composerActionInk is the fill and glyph color of the composer's action
// control. The send control is the window's primary action and takes the
// accent pair; the stop control keeps the plain ink, so the accent still marks
// one thing.
type composerActionStyle struct{ tint, ink s.Color }

func composerActionInk(a *App, mode composerSendMode) composerActionStyle {
	if mode == composerStop {
		return composerActionStyle{tint: a.palette.Text, ink: a.palette.Background}
	}
	return composerActionStyle{tint: a.palette.Accent, ink: a.palette.AccentOn}
}

func (p composerSurfaceProps) submit(text, delivery string) bool {
	// Direct text input and restored drafts bypass the clipboard command.
	if chromeInvitation.MatchString(text) {
		return false
	}
	if p.onResume != nil && p.action != nil && !composerHasContent(text, 0) {
		if mode, enabled := p.action(false); mode == composerResume {
			if enabled {
				p.onResume()
			}
			return enabled
		}
	}
	return p.onSend(text, delivery)
}
