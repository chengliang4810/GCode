package engine

import (
	"errors"
	"fmt"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

var subagentEffortIDs = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

func (e *Engine) selectConcreteSubagentLocked(
	selection contracts.ModelSelection,
	providers []model.Provider,
	parentID string,
) (modelTarget, string, error) {
	parent := e.parentTargetLocked(parentID)
	inherit := selection.ModelID == "" || selection.ModelID == "inherit"
	var target modelTarget
	if inherit {
		if parent == nil {
			return target, "", errors.New("the parent has no available model to inherit")
		}
		target = *parent
		if selection.Reasoning == "" {
			return target, "", nil
		}
	} else {
		p, selected, err := resolveConfiguredModel(providers, selection.ModelID)
		if err != nil {
			if parent != nil {
				return *parent, "The selected model is unavailable. Using the parent model and reasoning level.", nil
			}
			return target, "", err
		}
		target = modelTarget{provider: p, model: selected}
	}
	if selection.Reasoning == "" {
		effort, err := target.model.ResolveEffort("")
		target.effort = effort
		return target, "", err
	}
	requested := model.EffortID(selection.Reasoning)
	if effort, ok := contracts.MatchReasoningLevel(target.model.ReasoningLevels, requested); ok {
		target.effort = effort
		if requested != effort {
			return target, "The model used an available reasoning level because it does not support the requested level.", nil
		}
		return target, "", nil
	}
	if parent == nil {
		return target, "", fmt.Errorf("model %q does not support the requested reasoning effort %q", target.key(), requested)
	}
	return *parent, "The selected model has no compatible reasoning level. Using the parent model and reasoning level.", nil
}

func newSubagentModelDecision(s contracts.Session) contracts.SubagentModelDecision {
	requested := s.ModelID
	if requested == "" {
		requested = "inherit"
	}
	return contracts.SubagentModelDecision{RequestedModel: requested, RequestedEffort: model.EffortID(s.ReasoningLevel)}
}

func modelDecisionText(decision contracts.SubagentModelDecision) string {
	if decision.Reason == "" {
		return ""
	}
	return fmt.Sprintf("\nModel selection: requested %s (%s); actual %s (%s). Inform the user: %s",
		decision.RequestedModel, decision.RequestedEffort, decision.ActualModel,
		decision.ActualEffort, decision.Reason)
}

func (e *Engine) recordSubagentModelLocked(run *activeRun, target modelTarget, reason string) {
	if run.subagent == nil {
		return
	}
	run.modelDecision.ActualModel, run.modelDecision.ActualEffort = target.key(), target.effort
	if reason != "" {
		run.modelDecision.Reason = reason
	}
}
