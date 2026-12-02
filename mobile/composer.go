package main

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

type composerMetadata struct {
	model        string
	canPickModel bool
	usage        contracts.ContextUsage
}

func (l *link) composerMetadata(sessionID string) composerMetadata {
	l.mu.Lock()
	defer l.mu.Unlock()
	state := l.mirror.state
	info := composerMetadata{usage: state.ContextUsage[sessionID]}
	for _, session := range state.Sessions {
		if session.ID == sessionID {
			info.model = session.ModelID
			info.canPickModel = l.phase == phaseLive && len(state.Models) != 0 && session.SubagentType == ""
			break
		}
	}
	if info.model != "" {
		for _, model := range state.Models {
			if model.ID == info.model && model.Label != "" {
				info.model = model.Label
				return info
			}
		}
		// Provider-local model ids omit the prefix the host uses for routing.
		if _, local, ok := strings.Cut(info.model, "/"); ok && local != "" {
			info.model = local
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
	ui.Column(c).FillWidth().Shrink(0).Padding(0, k.ComposerInset, 0, k.ComposerInset).
		Children(func() {
			a.conversationAttachments(c, k)
			ui.Row(c).FillWidth().MinHeight(k.ComposerHeight).AlignItems(ui.End).
				Background(k.Card).Radius(k.ComposerHeight/2).Border(k.Hairline, k.Border).Children(func() {
				composerAction(c.Key("composer-add"), k, a.t("Add files"), "plus", composerActionOptions{
					disabled: position.pickingAttachments, action: a.openComposerAdd,
				})
				ui.TextAreaBase(c.Key(position), &position.draft).
					Grow(1).Basis(0).MinWidth(0).MinHeight(k.TapTarget).MaxHeight(k.TapTarget*3).
					Lines(1, 4).FixedLineHeight(lineHeight).Padding(padY, k.GapSmall).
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
						circle: true, disabled: position.pickingAttachments || position.sendingAttachments, action: a.send,
					})
				} else if !status.Running {
					ui.Box(c).Width(k.GapSmall).Shrink(0)
				}
			})
			a.composerFooter(c, k, a.link.composerMetadata(a.openSession))
		})
}

type composerActionOptions struct {
	circle, disabled bool
	action           func()
}

func composerAction(c *ui.Context, k tokens, label, glyph string, options composerActionOptions) {
	button := ui.ButtonBase(c).Size(k.TapTarget, k.TapTarget).Shrink(0).
		AlignItems(ui.Center).Justify(ui.Center).Label(label).Disabled(options.disabled)
	button.Children(func() {
		if !options.circle {
			ink := k.Text
			if button.Pressed() {
				ink = k.Muted
			}
			ui.Icon(c, icon(glyph)).Size(k.ComposerIcon, k.ComposerIcon).TextColor(ink).AccessHidden(true)
			return
		}
		fill := k.AccentFill
		if button.Pressed() || options.disabled {
			fill = k.Muted
		}
		face := ui.Column(c).Size(k.ComposerAction, k.ComposerAction).Radius(k.ComposerAction / 2).
			Background(fill).AlignItems(ui.Center).Justify(ui.Center).AccessHidden(true)
		face.Children(func() {
			size := k.ComposerIcon
			if glyph == "stop" {
				size = k.Body
			}
			ui.Icon(c, icon(glyph)).Size(size, size).TextColor(k.AccentOn)
		})
	})
	button.OnClick(options.action)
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
	if title == "" {
		title = a.t("Select model")
	}
	button := ui.ButtonBase(c.Key("composer-model")).FillWidth().Height(k.ComposerFooterHeight).
		AlignItems(ui.Center).Gap(k.GapSmall).Label(title).Description(a.t("Select model")).
		OnClick(func() { a.openConversationPanel(conversationModel) })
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
	ui.ButtonBase(c.Key("composer-context")).Height(k.ComposerFooterHeight).AlignItems(ui.Center).Shrink(0).Gap(k.GapSmall).
		Label(a.t("Context usage") + " " + label).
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
