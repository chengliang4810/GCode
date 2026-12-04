package desktop

import (
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func (a *App) modelDecisionValue(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "—"
	}
	if value == contracts.SubagentInheritModel {
		return a.t("Inherit conversation model")
	}
	for _, candidate := range a.state.Models {
		if candidate.ID == value {
			return a.runtimeModelLabel(candidate)
		}
	}
	return value
}

func (a *App) modelDecisionDetails(c *ui.Context, key string, decision *contracts.SubagentModelDecision) {
	if decision == nil {
		return
	}
	ui.Column(c.Key(key)).FillWidth().Gap(2).Padding(6, 8).Radius(7).
		Background(a.palette.Text.Alpha(.035)).Children(func() {
		ui.Text(c.Key(key+":requested"), tr(c, "Requested model")+": "+a.modelDecisionValue(decision.RequestedModel)+effortSuffix(c, decision.RequestedEffort)).
			FillWidth().Wrap().FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted)
		ui.Text(c.Key(key+":actual"), tr(c, "Actual model")+": "+a.modelDecisionValue(decision.ActualModel)+effortSuffix(c, decision.ActualEffort)).
			FillWidth().Wrap().FontSize(design.TextSize(c, design.TextSmall))
		if reason := strings.TrimSpace(decision.Reason); reason != "" {
			ui.Text(c.Key(key+":reason"), tr(c, "Fallback reason")+": "+tr(c, reason)).FillWidth().Wrap().
				FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Readable(a.palette.Warning))
		}
	})
}

func effortSuffix(c *ui.Context, effort string) string {
	if effort = strings.TrimSpace(effort); effort != "" {
		return " / " + tr(c, effort)
	}
	return ""
}

func (a *App) subagentDecisionForSession(sessionID string) *contracts.SubagentModelDecision {
	for _, messages := range a.state.Messages {
		for _, message := range messages {
			for _, block := range message.Blocks {
				if block.Subagent == nil || block.Subagent.SessionID != sessionID || block.Subagent.ModelDecision == nil {
					continue
				}
				decision := *block.Subagent.ModelDecision
				return &decision
			}
		}
	}
	return nil
}
