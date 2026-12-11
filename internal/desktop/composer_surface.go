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

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// TODO(mygo 1.0): ui.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
// One native input/action surface for both owners. UI state and callbacks bind
// to the captured composer; the root App owns backend/settings work throughout.
type composerSurfaceProps struct {
	keyPrefix                                     string
	draft                                         *string
	input, surface                                *ui.Handle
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
	onPaste                func(ui.Services) bool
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
		composer.Bind(p.surface)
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
	displayText := prompt.doc.Text().String()
	if layout.hasDisplayText && layout.committedText == *p.draft {
		displayText = layout.displayText
	}
	// TODO(mygo 1.0): ui.ShapeRichText takes style attributes in place of a ui.Font in 1.0: s.Of(s.Font(family), s.FontSize(size), s.FontWeight(weight), s.Italic(…), s.FontFeatures(…), s.LineHeight(…))
	textWidth, _ := ui.ShapeRichText(promptMeasureSpans(prompt, displayText), font, 0).Size()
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
	inputHeight := min(260, max(inputFloor, prompt.state.ContentHeight+20))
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
		composer.Radius(radius).Height(geometry.height).Clip()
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
			body.Height(max(0, geometry.height-2))
		case !expanded:
			// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
			body.Height(compactHeight)
		}
		body.Children(func() {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			c.Key(p.keyPrefix + "input")
			// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
			services := c.Services()
			options := richtext.EditorOptions{
				Label: tr(p.inputLabel), Placeholder: tr("Do anything…"), Font: font, NoMarkdown: true,
				Theme:          &richtext.Theme{Text: a.palette.Text, Muted: a.palette.Faint, FixedLineHeight: lineHeight},
				State:          &prompt.state,
				ContentPadding: [4]float32{compactPaddingY, 8, compactPaddingY, 8},
			}
			options.OnCommand = func(name string) bool {
				if name != "paste" && name != "pasteAndMatchStyle" {
					return false
				}
				if p.onPaste != nil && p.onPaste(services) {
					return true
				}
				text := services.ReadClipboard()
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
				options.ContentPadding = geometry.content
			case expanded:
				options.ContentPadding = [4]float32{16, 16, 4, 16}
			}
			inputTextWidth := p.input.Bounds().W - options.ContentPadding[1] - options.ContentPadding[3]
			options.OnKey = func(key ui.Key, mods ui.Modifiers) bool {
				return a.promptKey(p, prompt, key, mods, font, inputTextWidth)
			}
			input := richtext.EditorBase(prompt.doc, options).Bind(p.input).MinWidth(0).FocusRing(false)
			a.promptInput(input, p, prompt)
			switch {
			case morph:
				input.Absolute().Top(0).Left(geometry.left).Right(geometry.right).Height(geometry.input).Padding(
					geometry.padding[0], geometry.padding[1], geometry.padding[2], geometry.padding[3],
				).Shrink(0)
			case expanded:
				input.FillWidth().Height(inputHeight).Padding(16, 16, 4, 16).Shrink(0)
			default:
				input.Absolute().Top(0).Left(36).Right(44+controlWidth).Height(compactHeight).Padding(compactPaddingY, 8)
			}
			// A plain native display snapshot includes preedit without writing it
			// into the draft. Re-evaluate after this input has consumed its edit.
			shown := prompt.state.DisplayText
			if shown != displayText {
				c.AnimationFrame()
			}
			layout.displayText, layout.committedText, layout.hasDisplayText = shown, *p.draft, true
			if p.autofocus {
				input.AutoFocus()
			}
			if p.focusPending != nil && *p.focusPending {
				p.input.Focus()
				*p.focusPending = false
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if expanded && !morph {
				ui.Box().Key("action-space").Style(s.Height(actionSpace), s.NoShrink(true))
			}
			c.Key(p.keyPrefix + "attach")
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			attach := ui.ButtonBase().Style(s.Position(s.Absolute), s.Left(inset), s.Bottom(actionBottom+2), s.Width(28), s.Height(28), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.TextColor(a.palette.Muted)).Label(tr(p.attachLabel)).Tooltip(tr(p.attachLabel))
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if attach.Hovered() {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				attach.Background(a.palette.Hover)
			}
			attach.Children(func() { icon("paperclip", 18) }).OnClick(p.onChooseAttach)
			// TODO(mygo 1.0): .MaxWidth(width * .45) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Key("controls").Bind(&layout.controls).Style(s.Position(s.Absolute), s.Right(inset+28+8), s.Bottom(actionBottom), s.Height(controlHeight), s.MinWidth(0), s.MaxWidth(width*.45), s.Gap(4), s.Align(s.Center)).Children(func() {
				if !p.editing {
					p.controls.modelTrigger()
					a.optimizeButton(p)
					p.controls.reasoningTrigger()
				}
			})
			c.Key(p.keyPrefix + "send")
			if p.sendMode == composerStop {
				a.controlStopButton(tr(p.stopLabel)).Style(s.Position(s.Absolute), s.Right(inset), s.Bottom(actionBottom+2)).OnClick(p.onStop)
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
			button := ui.ButtonBase().Style(s.Position(s.Absolute), s.Right(inset), s.Bottom(actionBottom+2), s.Width(28), s.Height(28), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.Background(colors.tint), s.TextColor(colors.ink)).Label(tr(label)).Tooltip(tr(label))
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
			if button.Hovered() || button.Pressed() {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				button.Background(a.palette.AccentStrong)
			}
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
	a.promptPanel(composer, p, prompt)
	if p.onFilesDrop != nil {
		// The framework polls for dropped files, and a drop asks for a
		// frame, so the paths arrive in the build after it.
		// TODO(mygo 1.0): DroppedFiles() is gone: use .OnFileDrop(func(files []string) { … })
		if paths := composer.DroppedFiles(); len(paths) > 0 {
			p.onFilesDrop(paths)
		}
	}
	// TODO(mygo 1.0): FileDragOver() is gone: use .OnFileDragOver(func(over bool) { … })
	if composer.FileDragOver() {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		composer.Border(1, a.palette.Accent)
	}
	// TODO(mygo 1.0): ui.Drop is gone: use el.OnDrop(func(v T, at ui.Point) { … })
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if file, ok := ui.Drop[workbench.FileDrag](composer); ok && p.onMention != nil {
		p.onMention(file)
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
