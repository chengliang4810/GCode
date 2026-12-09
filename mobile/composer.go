package main

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

type composerMetadata struct {
	model         string
	selectedModel contracts.Model
	effort        string
	canPickModel  bool
	missingRoute  bool
	usage         contracts.ContextUsage
}

func (l *link) composerMetadata(sessionID string) composerMetadata {
	l.mu.Lock()
	defer l.mu.Unlock()
	state := l.mirror.state
	info := composerMetadata{usage: state.ContextUsage[sessionID]}
	for _, session := range state.Sessions {
		if session.ID == sessionID {
			info.selectedModel = findComposerModel(state.Models, session.ModelID)
			info.model = composerModelLabel(session.ModelID, info.selectedModel)
			info.effort = session.ReasoningLevel
			if info.effort == "" {
				info.effort = defaultComposerEffort(info.selectedModel, "")
			}
			info.canPickModel = l.phase == phaseLive && len(state.Models) != 0 && session.SubagentType == ""
			info.missingRoute = info.canPickModel && contracts.IsVirtualModel(session.ModelID) && info.selectedModel.ID == ""
			if info.missingRoute {
				info.model, info.effort = "", ""
			}
			break
		}
	}
	return info
}

func (l *link) composerModels() []contracts.Model {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]contracts.Model(nil), l.mirror.state.Models...)
}

// conversationComposer stays pinned below the message history. Each draft's
// stable key keeps its native caret and selection as the send icon appears.
func (a *app) conversationComposer(c *ui.Context, k tokens, position *conversationNavigation, status conversationStatus) {
	lineHeight := k.Title * k.TranscriptLineHeight
	padY := max(k.GapSmall, (k.TapTarget-lineHeight)/2)
	pendingEdit := a.queueEditPending(c, position)
	pendingDraft := a.drafting && a.deviceNavigation().newChat.submitting
	metadata := a.currentComposerMetadata()
	ui.Column(c).FillWidth().Shrink(0).Padding(0, k.ComposerInset, 0, k.ComposerInset).
		Children(func() {
			a.composerProgress(c.Key(a.openSession), k, status)
			if label := a.outboxLabel(); label != "" {
				cardNote(c.Key("composer-outbox"), k, label, k.Muted).Role(ui.RoleStatus).Label(label)
			}
			a.conversationAttachments(c, k)
			ui.Row(c).FillWidth().MinHeight(k.ComposerHeight).AlignItems(ui.End).
				Background(k.Card).Radius(k.ComposerHeight/2).Border(k.Hairline, k.Border).Children(func() {
				composerAction(c.Key("composer-add"), k, a.t("Add files"), "plus", composerActionOptions{
					disabled: position.pickingAttachments || pendingEdit || pendingDraft, action: a.openComposerAdd,
				})
				ui.TextAreaBase(c.Key(position), &position.draft).
					Grow(1).Basis(0).MinWidth(0).MinHeight(k.TapTarget).MaxHeight(k.TapTarget*3).
					Lines(1, 4).FixedLineHeight(lineHeight).Padding(padY, k.GapSmall).Disabled(pendingEdit || pendingDraft).
					Label(a.t("Message the host")).Placeholder(a.t("Message…")).
					FontSize(k.Title).PlaceholderColor(k.Faint).CaretColor(k.AccentInk)
				if status.Running {
					label := a.t("Stop")
					if status.Stopping {
						label = a.t("Stopping…")
					}
					composerAction(c.Key("composer-stop"), k, label, "stop", composerActionOptions{
						circle: true, disabled: status.Stopping, action: a.stopRun,
					})
				}
				if strings.TrimSpace(position.draft) != "" || len(position.attachments) != 0 {
					composerAction(c.Key("composer-send"), k, a.t("Send"), "arrow-up", composerActionOptions{
						circle: true, disabled: position.pickingAttachments || position.sendingAttachments || pendingEdit || pendingDraft || metadata.missingRoute, action: a.send,
					})
				} else if !status.Running {
					ui.Box(c).Width(k.GapSmall).Shrink(0)
				}
			})
			a.composerFooter(c, k, metadata)
		})
}

func (a *app) composerFooter(c *ui.Context, k tokens, metadata composerMetadata) {
	if metadata.model == "" && !metadata.canPickModel && metadata.usage.Tokens == nil && !metadata.usage.HasWindow() {
		ui.Box(c).Height(k.GapMid).Shrink(0)
		return
	}
	ui.Row(c).FillWidth().Height(k.ComposerFooterHeight).AlignItems(ui.Center).
		PaddingX(k.GapSmall).Gap(k.GapMid).Children(func() {
		model := ui.Row(c).Grow(1).Basis(0).MinWidth(0)
		model.Children(func() { a.composerModelTrigger(c, k, metadata) })
		a.composerEffortTrigger(c, k, metadata)
		a.composerUsage(c, k, metadata.usage)
	})
}

func (a *app) composerModelTrigger(c *ui.Context, k tokens, metadata composerMetadata) {
	show := func(label string) {
		ui.Text(c, label).Grow(1).Basis(0).MinWidth(0).FontSize(k.Body).
			TextColor(k.Muted).SingleLine()
	}
	if !metadata.canPickModel {
		if metadata.model != "" {
			show(metadata.model)
		}
		return
	}
	title := metadata.model
	if metadata.missingRoute {
		title = a.t("Please select a model")
	} else if title == "" {
		title = a.t("Select model")
	}
	button := composerFooterAction(c.Key("composer-model"), k, title).FillWidth().Description(a.t("Select model")).
		OnClick(func() { a.openComposerPicker(conversationModel) })
	button.Children(func() { show(title) })
}

func (a *app) composerUsage(c *ui.Context, k tokens, usage contracts.ContextUsage) {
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
	composerFooterAction(c.Key("composer-context"), k, a.t("Context usage")+" "+label).Shrink(0).
		OnClick(func() { a.openConversationPanel(conversationUsage) }).Children(func() {
		if known {
			ui.Box(c).Size(k.Label, k.Label).AccessHidden(true).Draw(func(p *ui.Painter, bounds ui.Rect) {
				paintComposerRing(p, bounds, 1, k.Divider)
				paintComposerRing(p, bounds, min(1, fraction), k.Muted)
			})
		}
		ui.Text(c, label).FontSize(k.Body).TextColor(k.Muted).FontFeatures("tnum").SingleLine()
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

func paintComposerRing(p *ui.Painter, bounds ui.Rect, fraction float64, ink ui.Color) {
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
