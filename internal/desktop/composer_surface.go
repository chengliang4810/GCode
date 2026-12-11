package desktop

import (
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/workbench"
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
	steerLabel, queueLabel                        string
	sendMode                                      composerSendMode
	canSend, running, autofocus                   bool
	// sendBlockReason is the i18n key for why a send cannot go through this
	// frame; empty when the composer can send or has nothing to say.
	sendBlockReason string
	hero, editing   bool
	// handoff carries the blank-canvas route the composer is leaving while
	// its dock clock runs; zero Amount means the pill is at rest.
	handoff                composerHandoff
	widthHint              float32
	renderStaged           func()
	onSend                 func(string) bool
	onStop, onChooseAttach func()
	onPaste                func(ui.Clipboard) bool
	onFilesDrop            func([]string)
	onMention              func(workbench.FileDrag)
	stopWithEscape         bool
	// sending is a message the app already accepted and is still delivering:
	// the button spins instead of only turning grey.
	sending      bool
	focusPending *bool
}

func (a *App) nativeComposerSurface(p composerSurfaceProps) {
	c := ui.Current()
	prompt := a.preparePromptEditor(p)
	if !p.editing {
		a.predictionBubbles(p)
	}
	radius := float32(22)
	if p.hero {
		radius = 26
	}
	composer := ui.Column().Key("native-composer").Style(s.Width(s.Fill), s.NoShrink(true), s.Radius(radius))
	if p.surface != nil {
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		composer.Draw(func(_ *ui.Painter, bounds ui.Rect) { *p.surface = bounds })
		ui.OnCleanup(func() { *p.surface = ui.Rect{} })
	}
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	layout := ui.Local(composer, "layout", func() composerLayoutState { return composerLayoutState{} })
	width := composer.Bounds().W
	if p.widthHint > 0 && (width <= 0 || layout.lastWidthHint != p.widthHint) {
		width = p.widthHint
	}
	if width <= 0 {
		width = 736
	}
	controlWidth := layout.controls.Bounds().W
	if controlWidth <= 0 {
		controlWidth = min(width*.45, 300)
	}
	controlWidth = min(controlWidth, width*.45)
	font := ui.Font{Family: design.Font(a.state.Settings.Appearance.Font), Size: design.TextSize(design.TextBase)}
	lineHeight := font.Size * 1.625
	controlHeight := composerControlHeight()
	compactHeight := max(composerCompactHeight-2, lineHeight, controlHeight+8)
	// Center the line in the compact box while keeping the box at least as
	// tall as the effective line height. The system text scale can be larger
	// than the historical 14px single-row geometry.
	compactPaddingY := max(0, (compactHeight-lineHeight)/2)
	displayText := prompt.displayText()
	textWidth := ui.ShapeRichText(promptMeasureSpans(prompt, displayText), s.Of(s.Font(font.Family), s.FontSize(font.Size)), 0).Width
	expanded, settle := layout.update(c.Now(), textWidth, composerCompactCapacity(width, controlWidth), composerHasNewline(displayText))
	expanded = expanded || p.hero
	if settle > 0 {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(settle)
	}
	// The blank canvas forces the tall input; an established thread uses the
	// flip's committed mode. These are the two ends the dock handoff eases
	// between, so the pill keeps one layout while only its box morphs.
	inputFloor := float32(60)
	if p.hero {
		inputFloor = 76
	}
	inputFloor = max(inputFloor, lineHeight+20)
	contentWidth := max(1, width-32)
	contentLayout := ui.ShapeRichText(promptMeasureSpans(prompt, displayText), s.Of(s.Font(font.Family), s.FontSize(font.Size), s.FixedLineHeight(lineHeight)), contentWidth)
	inputHeight := min(260, max(inputFloor, contentLayout.Height+20))
	actionSpace := max(composerActionsHeight, controlHeight+8)
	natural := compactHeight + 2
	if expanded {
		natural = inputHeight + actionSpace + 2
	}
	morph := p.handoff.Amount > 0 && p.handoff.Height > 0
	var geometry composerMorphGeometry
	if morph {
		geometry = composerMorphGeometryOf(
			composerRouteStyle{hero: p.hero, expanded: expanded},
			composerRouteStyle{hero: p.handoff.Hero, expanded: p.handoff.Expanded, height: p.handoff.Height},
			p.handoff.Amount, natural, compactPaddingY, controlWidth,
		)
		radius = geometry.radius
		// TODO(mygo 1.0): .Clip is an attribute now: put s.Overflow(s.Clip) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		composer.Style(s.Radius(radius), s.Height(geometry.height), s.Overflow(s.Clip))
	}
	// Committed bounds arrive after layout. One following frame learns the
	// controls' real width after a resize or label change, without a worker.
	controlKey := p.controls.modelLabel() + p.controls.reasoning
	if layout.lastWidth != width || layout.lastWidthHint != p.widthHint || layout.lastDraft != *p.draft || layout.lastControls != controlKey {
		// TODO(mygo 1.0): c.AnimationFrame is gone: an animated value (ui.NewAnimated, ui.Spring) or ui.OnFrame asks for frames while it moves; in a Draw, p.RepaintNext()
		c.AnimationFrame()
		layout.lastWidth, layout.lastDraft, layout.lastControls = width, *p.draft, controlKey
		layout.lastWidthHint = p.widthHint
	}
	// Collapsed bottoms sit on the 4px grid; the expanded route already did.
	inset, actionBottom := float32(8), float32(8)
	if expanded {
		inset, actionBottom = 12, 8
	}
	if morph {
		inset, actionBottom = geometry.inset, geometry.actionBottom
	}
	// The frosted surface goes on after the morph settles the pill's shape:
	// its tint and hairline follow the radius the pill has this frame.
	composer = a.frostedComposer(composer, radius)
	var input ui.Element
	composer.Children(func() {
		if p.renderStaged != nil {
			p.renderStaged()
		}
		// Both modes retain this body and the same keyed input. Only positions
		// change, preserving the native editor's IME, undo, focus and selection.
		body := ui.Column().Key("body").Style(s.Width(s.Fill), s.NoShrink(true))
		switch {
		case morph:
			// Mid-handoff the box is explicit; controls pinned to its bottom
			// stay put while the top edge sweeps past the text.
			// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
			body.Style(s.Height(max(0, geometry.height-2)))
		case !expanded:
			// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
			body.Style(s.Height(compactHeight))
		}
		body.Children(func() {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			services := c.Clipboard()
			contentPadding := [4]float32{compactPaddingY, 8, compactPaddingY, 8}
			options := richtext.EditorOptions{
				Label: tr(p.inputLabel), Placeholder: tr("Do anything…"), Font: font.Family,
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
				for _, part := range contracts.ParsePrompt(text) {
					if part.Reference != nil {
						prompt.doc.Insert(a.promptText(text))
						return true
					}
				}
				return false
			}
			if suggestion := a.inlinePrediction(p); suggestion != "" {
				options.Placeholder = suggestion + "  ⇥"
			}
			switch {
			case morph:
				contentPadding = geometry.content
			case expanded:
				contentPadding = [4]float32{16, 16, 4, 16}
			}
			options.OnKey = func(key ui.Key, mods ui.Modifiers) bool {
				inputTextWidth := input.Bounds().W - contentPadding[1] - contentPadding[3]
				return a.promptKey(p, prompt, key, mods, font, inputTextWidth)
			}
			input = richtext.EditorBase(prompt.doc, options).Key(p.keyPrefix + "input").Style(s.MinWidth(0)).FocusRing(false)
			switch {
			case morph:
				input.Style(s.Position(s.Absolute), s.Top(0), s.Left(geometry.left), s.Right(geometry.right), s.Height(geometry.input),
					s.Padding(geometry.padding[0], geometry.padding[1], geometry.padding[2], geometry.padding[3]), s.Shrink(0))
			case expanded:
				input.Style(s.Width(s.Fill), s.Height(inputHeight), s.Padding(16, 16, 4, 16), s.Shrink(0))
			default:
				input.Style(s.Position(s.Absolute), s.Top(0), s.Left(36), s.Right(44+controlWidth),
					s.Height(compactHeight), s.Padding(compactPaddingY, 8))
			}
			preedit := ui.NewSignal(prompt.preedit)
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
			ui.Watch(input.Focused, func(focused, _ bool) { p.input.focused = focused })
			input.DrawOver(func(_ *ui.Painter, bounds ui.Rect) { p.input.bounds = bounds })
			ui.OnCleanup(func() {
				p.input.focused = false
				p.input.bounds = ui.Rect{}
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if expanded && !morph {
				ui.Box().Key("action-space").Style(s.Height(actionSpace), s.NoShrink(true))
			}
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			attach := ui.ButtonBase().Key(p.keyPrefix+"attach").Style(s.Position(s.Absolute), s.Left(inset), s.Bottom(actionBottom+2), s.Width(28), s.Height(28), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.TextColor(a.palette.Muted)).Label(tr(p.attachLabel)).Tooltip(tr(p.attachLabel))
			attach.Style(s.Hover(s.Background(a.palette.Hover)))
			attach.Children(func() { icon("paperclip", 18) }).OnClick(p.onChooseAttach)
			// TODO(mygo 1.0): .MaxWidth(width * .45) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Key("controls").Bind(&layout.controls).Style(s.Position(s.Absolute), s.Right(inset+28+8), s.Bottom(actionBottom), s.Height(controlHeight), s.MinWidth(0), s.MaxWidth(width*.45), s.Gap(4), s.Align(s.Center)).Children(func() {
				if !p.editing {
					p.controls.modelTrigger()
					a.optimizeButton(p)
					p.controls.reasoningTrigger()
				}
			})
			if p.sendMode == composerStop {
				a.controlStopButton(tr(p.stopLabel)).Key(p.keyPrefix+"send").Style(s.Position(s.Absolute), s.Right(inset), s.Bottom(actionBottom+2)).OnClick(p.onStop)
				return
			}
			label := p.sendLabel
			switch p.sendMode {
			case composerSteer:
				label = p.steerLabel
			case composerQueue:
				label = p.queueLabel
			}
			colors := composerActionInk(a, p.sendMode)
			// TODO(mygo 1.0): .Background(colors.tint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(colors.ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			button := ui.ButtonBase().Key(p.keyPrefix+"send").Style(s.Position(s.Absolute), s.Right(inset), s.Bottom(actionBottom+2), s.Width(28), s.Height(28), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.Background(colors.tint), s.TextColor(colors.ink)).Label(tr(label)).Tooltip(tr(label))
			button.Style(s.Hover(s.Background(a.palette.AccentStrong)), s.Pressed(s.Background(a.palette.AccentStrong)))
			button.Children(func() {
				// Show the send in flight inside the button.
				if p.sending {
					// TODO(mygo 1.0): .TextColor(colors.ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(colors.ink))
				} else {
					icon("arrow-up", 14)
				}
			})
			button.Disabled(!p.canSend).OnClick(func() { p.onSend(*p.draft) })
		})
	})
	a.promptPanel(composer, p, prompt, func() { input.Focus() })
	if p.onFilesDrop != nil {
		over := ui.NewSignal(false)
		composer.OnFileDrop(p.onFilesDrop).OnFileDragOver(over.Set).Style(s.Dynamic(func() s.Attr {
			if over.Get() {
				return s.Of(s.BorderWidth(1), s.BorderColor(a.palette.Accent))
			}
			return s.Of()
		}))
	}
	if p.onMention != nil {
		composer.OnDrop(func(file workbench.FileDrag, _ ui.Point) { p.onMention(file) })
	}
	if p.keyPrefix == "" {
		// The handoff leaves from this route's own geometry. The measured box
		// is a frame old, so the height this frame committed is kept beside
		// it: a draft typed and sent within one frame batch still hands off
		// its tall pill instead of the previous, shorter one.
		a.composerPillBox = composer.LayoutBounds()
		a.composerPillHeight = max(natural, a.composerPillBox.H)
		a.composerExpanded = expanded || p.hero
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
