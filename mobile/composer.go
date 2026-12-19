package main

import (
	"math"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

type composerMetadata struct {
	model         string
	selectedModel contracts.Model
	effort        string
	canPickModel  bool
	missingModel  bool
	usage         contracts.ContextUsage
}

func (l *link) composerMetadata(sessionID string) composerMetadata {
	l.mu.Lock()
	defer l.mu.Unlock()
	state := l.mirror.state
	info := composerMetadata{usage: state.ContextUsage[sessionID]}
	for _, session := range state.Sessions {
		if session.ID == sessionID {
			models := state.ChoicesFor(session.ProjectID).Models
			info.selectedModel = findComposerModel(models, session.ModelID)
			info.model = composerModelLabel(session.ModelID, info.selectedModel)
			info.effort = session.ReasoningLevel
			if info.effort == "" {
				info.effort = defaultComposerEffort(info.selectedModel, "")
			}
			info.canPickModel = l.phase == phaseLive && len(models) != 0 && !session.ManagedExecution()
			info.missingModel = info.canPickModel && session.ModelID != "" && info.selectedModel.ID == ""
			if info.missingModel {
				info.model, info.effort = "", ""
			}
			break
		}
	}
	return info
}

func (a *app) composerModels() []contracts.Model {
	l := a.link
	l.mu.Lock()
	defer l.mu.Unlock()
	state := &l.mirror.state
	projectID := ""
	if a.isDraftComposer() {
		projectID = a.deviceNavigation().newChat.projectID
	} else if i := state.SessionIndex(a.openSession); i >= 0 {
		projectID = state.Sessions[i].ProjectID
	}
	return append([]contracts.Model(nil), state.ChoicesFor(projectID).Models...)
}

func (a *app) conversationComposer(k tokens, position *conversationNavigation, status conversationStatus) {
	lineHeight := k.Title * k.TranscriptLineHeight
	padY := max(k.GapSmall, (k.TapTarget-lineHeight)/2)
	revision := position.composerChanges()
	locked := func() bool {
		revision.Get()
		return a.drafting && a.deviceNavigation().newChat.submitting
	}
	type changes struct{ host, draft uint64 }
	composerState := func() changes { return changes{a.hostRevision.Get(), revision.Get()} }
	type runControls struct{ running, stopping bool }
	run := ui.NewMemo(func() runControls {
		a.hostRevision.Get()
		if a.drafting {
			return runControls{}
		}
		running, stopping := a.link.runState(a.openSession)
		return runControls{running, stopping}
	})
	// TODO(mygo 1.0): .Padding(k.ComposerInset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(0, k.ComposerInset, 0, k.ComposerInset)).
		Children(func() {
			// TODO(mygo 1.0): composerProgress no longer takes a context: give the key to the element it makes with .Key
			a.composerProgress(k, status)
			if label := a.outboxLabel(); label != "" {
				// TODO(mygo 1.0): cardNote no longer takes a context: give the key to the element it makes with .Key
				cardNote(k, label, k.Muted).Role(ui.RoleStatus).Label(label)
			}
			ui.DynamicOn(composerState, func(_ changes) { a.conversationAttachments(k) })
			// TODO(mygo 1.0): .MinHeight(k.ComposerHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(k.Card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Radius(k.ComposerHeight / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Border(k.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Width(s.Fill), s.MinHeight(k.ComposerHeight), s.Align(s.End), s.Background(k.Card), s.Radius(k.ComposerHeight/2), s.BorderWidth(k.Hairline), s.BorderColor(k.Border)).Children(func() {
				// TODO(mygo 1.0): composerAction no longer takes a context: give the key to the element it makes with .Key
				ui.DynamicOn(func() bool {
					pending := locked()
					return pending || position.pickingAttachments
				}, func(disabled bool) {
					composerAction(k, a.t("Add files"), "plus", composerActionOptions{disabled: disabled, action: a.openComposerAdd})
				})
				// TODO(mygo 1.0): .MinHeight(k.TapTarget) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .MaxHeight(k.TapTarget * 3) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .FixedLineHeight(lineHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FixedLineHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Padding(padY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .FontSize(k.Title) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .PlaceholderColor(k.Faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.PlaceholderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .CaretColor(k.AccentInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.CaretColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				draft := position.draftSignal()
				input := ui.TextAreaBase(draft).
					Lines(1, 4).
					Placeholder(a.t("Message…"))
				input.Key(position).
					Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(k.TapTarget), s.MaxHeight(k.TapTarget*3), s.FixedLineHeight(lineHeight), s.Padding(padY, k.GapSmall), s.FontSize(k.Title), s.PlaceholderColor(k.Faint), s.CaretColor(k.AccentInk)).Disabled(locked).
					Label(a.t("Message the host"))

				ui.DynamicOn(run.Get, func(state runControls) {
					if !state.running {
						return
					}
					label := a.t("Stop")
					if state.stopping {
						label = a.t("Stopping…")
					}
					// TODO(mygo 1.0): composerAction no longer takes a context: give the key to the element it makes with .Key
					composerAction(k, label, "stop", composerActionOptions{
						circle: true, disabled: state.stopping, action: a.stopRun,
					})
				})
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				ui.Show(func() bool {
					revision.Get()
					return strings.TrimSpace(draft.Get()) != "" || len(position.attachments) != 0
				}, func() {
					// TODO(mygo 1.0): composerAction no longer takes a context: give the key to the element it makes with .Key
					type action struct {
						disabled bool
						delivery string
					}
					ui.DynamicOn(func() action {
						a.hostRevision.Get()
						state := action{disabled: locked() || position.pickingAttachments || position.sendingAttachments || a.currentComposerMetadata().missingModel}
						if !a.drafting {
							state.delivery = a.link.activeDelivery(a.openSession)
						}
						return state
					}, func(state action) {
						label := "Send"
						switch state.delivery {
						case contracts.DeliverySteer:
							label = "Steer the running response"
						case contracts.DeliveryFollowUp:
							label = "Queue for the next turn"
						}
						composerAction(k, a.t(label), "arrow-up", composerActionOptions{circle: true, disabled: state.disabled, action: a.send})
					})
				}, func() {
					ui.DynamicOn(composerState, func(changes) {
						if run.Peek().running {
							return
						}
						if !a.drafting && a.link != nil {
							if runID := a.link.retryableConversationRun(a.openSession); runID != "" {
								state := a.chatActions()
								disabled := locked() || !a.link.connected() || state.retrying || state.acceptedRetryRun == runID || position.pickingAttachments || position.sendingAttachments || a.currentComposerMetadata().missingModel
								composerAction(k, a.t("Continue execution"), "action-play", composerActionOptions{circle: true, disabled: disabled, action: func() { a.retryConversation(state, runID) }})
								return
							}
						}
						ui.Box().Style(s.Width(k.GapSmall), s.NoShrink(true))
					})
				})
			})
			ui.DynamicOn(composerState, func(_ changes) { a.composerFooter(k, a.currentComposerMetadata()) })
		})
}

func (a *app) composerFooter(k tokens, metadata composerMetadata) {
	if metadata.model == "" && !metadata.canPickModel && metadata.usage.Tokens == nil && !metadata.usage.HasWindow() {
		// TODO(mygo 1.0): .Height(k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Height(k.GapMid), s.NoShrink(true))
		return
	}
	// TODO(mygo 1.0): .Height(k.ComposerFooterHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .PaddingX(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Width(s.Fill), s.Height(k.ComposerFooterHeight), s.Align(s.Center), s.Padding(0, k.GapSmall, 0, k.GapSmall), s.Gap(k.GapMid)).Children(func() {
		model := ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
		model.Children(func() { a.composerModelTrigger(k, metadata) })
		a.goalTrigger(k)
		a.planModeTrigger(k)
		a.composerEffortTrigger(k, metadata)
		a.composerUsage(k, metadata.usage)
	})
}

func (a *app) composerModelTrigger(k tokens, metadata composerMetadata) {
	show := func(label string) {
		// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(label).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(k.Body), s.TextColor(k.Muted), s.SingleLine(true))
	}
	if !metadata.canPickModel {
		if metadata.model != "" {
			show(metadata.model)
		}
		return
	}
	title := metadata.model
	if metadata.missingModel {
		title = a.t("Please select a model")
	} else if title == "" {
		title = a.t("Select model")
	}
	// TODO(mygo 1.0): composerFooterAction no longer takes a context: give the key to the element it makes with .Key
	button := composerFooterAction(k, title).Style(s.Width(s.Fill)).Description(a.t("Select model")).
		OnClick(func() { a.openComposerPicker(conversationModel) })
	button.Children(func() { show(title) })
}

func (a *app) composerUsage(k tokens, usage contracts.ContextUsage) {
	if usage.Tokens == nil && !usage.HasWindow() {
		return
	}
	used, limit := "—", "—"
	if usage.Tokens != nil {
		used = compactComposerCount(*usage.Tokens)
	}
	if usage.HasWindow() {
		limit = compactComposerCount(*usage.Window)
	}
	label := used + " / " + limit
	fraction, known := usage.Fraction()
	// TODO(mygo 1.0): composerFooterAction no longer takes a context: give the key to the element it makes with .Key
	composerFooterAction(k, a.t("Context usage")+" "+label).Style(s.NoShrink(true)).
		OnClick(func() { a.openConversationPanel(conversationUsage) }).Children(func() {
		if known {
			// TODO(mygo 1.0): .Size(k.Label) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(k.Label), s.Height(k.Label)).AccessHidden(true).Draw(func(p *ui.Painter, bounds ui.Rect) {
				paintComposerRing(p, bounds, 1, k.Divider)
				paintComposerRing(p, bounds, min(1, fraction), k.Muted)
			})
		}
		// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(label).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.FontFeatures("tnum"), s.SingleLine(true))
	})
}

func compactComposerCount(n uint64) string {
	for _, unit := range []struct {
		min uint64
		tag string
	}{{1_000_000_000, "B"}, {1_000_000, "M"}, {1000, "K"}} {
		if n >= unit.min {
			return strings.TrimSuffix(strconv.FormatFloat(float64(n)/float64(unit.min), 'f', 1, 64), ".0") + unit.tag
		}
	}
	return strconv.FormatUint(n, 10)
}

func paintComposerRing(p *ui.Painter, bounds ui.Rect, fraction float64, ink s.Color) {
	if fraction <= 0 {
		return
	}
	steps := max(2, int(math.Ceil(40*fraction)))
	radius := bounds.W/2 - 1
	centerX, centerY := bounds.X+bounds.W/2, bounds.Y+bounds.H/2
	var arc ui.Path
	arc.MoveTo(centerX, centerY-radius)
	for i := 1; i <= steps; i++ {
		angle := -math.Pi/2 + 2*math.Pi*fraction*float64(i)/float64(steps)
		arc.LineTo(centerX+radius*float32(math.Cos(angle)), centerY+radius*float32(math.Sin(angle)))
	}
	p.StrokePath(&arc, 2, ink)
}
