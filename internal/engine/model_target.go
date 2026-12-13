package engine

import "gcode/internal/model"

type modelTarget struct {
	provider model.Provider
	model    model.Model
	effort   string
}

func (t modelTarget) key() string { return t.provider.ID + "/" + t.model.ID }

func concreteTarget(providers []model.Provider, key, reasoning string) (modelTarget, error) {
	p, selected, err := resolveConfiguredModel(providers, key)
	if err != nil {
		return modelTarget{}, err
	}
	effort, err := selected.ResolveEffort(reasoning)
	return modelTarget{provider: p, model: selected, effort: effort}, err
}

func (e *Engine) parentTargetLocked(parentID string) *modelTarget {
	if run := e.runs[parentID]; run != nil {
		target, err := concreteTarget(run.providers, run.selection.ModelID, run.selection.Reasoning)
		if err == nil {
			return &target
		}
	}
	if accepted, ok := e.taskModels[parentID]; ok {
		target, err := concreteTarget(accepted.providers, accepted.selection.ModelID, accepted.selection.Reasoning)
		if err == nil {
			return &target
		}
	}
	if index := e.sessionIndex(parentID); index >= 0 {
		parent := e.state.Sessions[index]
		target, err := concreteTarget(e.providers, parent.ModelID, parent.ReasoningLevel)
		if err == nil {
			return &target
		}
	}
	return nil
}
