package main

import (
	"math"
	"strconv"
	"strings"

	"gcode/internal/contracts"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type composerMetadata struct {
	model         string
	selectedModel contracts.Model
	effort        string
	canPickModel  bool
	missingModel  bool
	usage         contracts.ContextUsage
	totals        contracts.ModelRequestTotals
}

func (l *link) composerMetadata(sessionID string) composerMetadata {
	l.mu.Lock()
	defer l.mu.Unlock()
	state := l.mirror.state
	info := composerMetadata{usage: state.ContextUsage[sessionID], totals: state.Metrics[sessionID].Summary.Totals}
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
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(0, k.ComposerInset, 0, k.ComposerInset)).
		Children(func() {
			a.composerProgress(k, status)
			if label := a.outboxLabel(); label != "" {
				cardNote(k, label, k.Muted).Role(ui.RoleStatus).Label(label)
			}
			ui.DynamicOn(composerState, func(_ changes) { a.conversationAttachments(k) })
			ui.Row().Style(s.Width(s.Fill), s.MinHeight(k.ComposerHeight), s.Align(s.End), s.Background(k.Card), s.Radius(k.ComposerHeight/2), s.BorderWidth(k.Hairline), s.BorderColor(k.Border)).Children(func() {
				ui.DynamicOn(func() bool {
					pending := locked()
					return pending || position.pickingAttachments
				}, func(disabled bool) {
					composerAction(k, a.t("Add files"), "plus", composerActionOptions{disabled: disabled, action: a.openComposerAdd})
				})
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
					composerAction(k, label, "stop", composerActionOptions{
						circle: true, disabled: state.stopping, action: a.stopRun,
					})
				})
				ui.Show(func() bool {
					revision.Get()
					return strings.TrimSpace(draft.Get()) != "" || len(position.attachments) != 0
				}, func() {
					type action struct {
						disabled bool
						delivery string
					}
					ui.DynamicOn(func() action {
						a.hostRevision.Get()
						state := action{disabled: locked() || position.pickingAttachments || position.sendingAttachments || a.currentComposerMetadata().missingModel}
						if !a.drafting {
							state.delivery = a.link.activeDelivery(a.openSession, "")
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
						button := composerAction(k, a.t(label), "arrow-up", composerActionOptions{circle: true, disabled: state.disabled, action: func() { a.send("") }})
						if state.delivery != "" && !state.disabled {
							button.PopoverMenu(func(menu *ui.Menu) {
								menu.ItemStyle(s.MinHeight(k.TapTarget))
								menu.Item(a.t("Steer the running response")).ID(contracts.DeliverySteer).OnClick(func() { a.send(contracts.DeliverySteer) })
								menu.Item(a.t("Queue for the next turn")).ID(contracts.DeliveryFollowUp).OnClick(func() { a.send(contracts.DeliveryFollowUp) })
							})
						}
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

func (m composerMetadata) hasUsage() bool {
	return m.usage.Tokens != nil || m.usage.HasWindow() || m.totals.Requests > m.totals.UnknownUsage || m.totals.Input+m.totals.Output > 0
}

func (a *app) composerFooter(k tokens, metadata composerMetadata) {
	if metadata.model == "" && !metadata.canPickModel && !metadata.hasUsage() {
		ui.Box().Style(s.Height(k.GapMid), s.NoShrink(true))
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(k.ComposerFooterHeight), s.Align(s.Center), s.Padding(0, k.GapSmall, 0, k.GapSmall), s.Gap(k.GapMid)).Children(func() {
		model := ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
		model.Children(func() { a.composerModelTrigger(k, metadata) })
		a.goalTrigger(k)
		a.planModeTrigger(k)
		a.composerEffortTrigger(k, metadata)
		a.composerUsage(k, metadata)
	})
}

func (a *app) composerModelTrigger(k tokens, metadata composerMetadata) {
	show := func(label string) {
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
	button := composerFooterAction(k, title).Style(s.Width(s.Fill)).Description(a.t("Select model")).
		OnClick(func() { a.openComposerPicker(conversationModel) })
	button.Children(func() { show(title) })
}

func (a *app) composerUsage(k tokens, meta composerMetadata) {
	usage := meta.usage
	if !meta.hasUsage() {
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
	title := a.t("Context usage")
	if usage.Tokens == nil && !usage.HasWindow() {
		label = compactComposerCount(uint64(max(0, meta.totals.Input+meta.totals.Output)))
		title = a.t("Total tokens")
	}
	fraction, known := usage.Fraction()
	composerFooterAction(k, title+" "+label).Style(s.NoShrink(true)).
		OnClick(func() { a.openConversationPanel(conversationUsage) }).Children(func() {
		if known {
			ui.Box().Style(s.Width(k.Label), s.Height(k.Label)).AccessHidden(true).Draw(func(p *ui.Painter, bounds ui.Rect) {
				paintComposerRing(p, bounds, 1, k.Divider)
				paintComposerRing(p, bounds, min(1, fraction), k.Muted)
			})
		}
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
