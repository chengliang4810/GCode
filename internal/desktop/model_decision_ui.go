package desktop

import (
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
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

func (a *App) modelDecisionDetails(key string, decision *contracts.SubagentModelDecision) {
	if decision == nil {
		return
	}
	// TODO(mygo 1.0): .Background(a.palette.Text.Alpha(.035)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key(key).Style(s.Width(s.Fill), s.Gap(2), s.Padding(6, 8), s.Radius(7), s.Background(a.palette.Text.Alpha(.035))).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("Requested model")+": "+a.modelDecisionValue(decision.RequestedModel)+effortSuffix(decision.RequestedEffort)).Key(key+":requested").
			Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
		ui.Text(tr("Actual model")+": "+a.modelDecisionValue(decision.ActualModel)+effortSuffix(decision.ActualEffort)).Key(key+":actual").
			Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall)))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if reason := strings.TrimSpace(decision.Reason); reason != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Warning)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Fallback reason")+": "+tr(reason)).Key(key+":reason").Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Readable(a.palette.Warning)))
		}
	})
}

func effortSuffix(effort string) string {
	if effort = strings.TrimSpace(effort); effort != "" {
		return " / " + tr(effort)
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
