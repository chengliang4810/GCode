package engine

import (
	"context"
	"fmt"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/modelcatalog"
	"path/filepath"
)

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

// bindModelLocked applies host-owned policy to every model consumer, including
// naming, compaction, hook models, subagents and provider checks.
func (e *Engine) bindModelLocked(provider model.Provider, selected model.Model) (*model.Gateway, error) {
	gateway, err := e.client.Bind(provider, selected)
	if err != nil {
		return nil, err
	}
	if e.state.Settings.General.RecordModelWire {
		directory, err := e.storage.Resolve(e.storage.ActiveRootID())
		if err != nil {
			return nil, fmt.Errorf("resolve model wire capture data directory: %w", err)
		}
		gateway.DiagnosticSecrets = e.diagnosticSecretsLocked()
		gateway.WireCaptureDirectory = filepath.Join(directory, "model-wire")
	}
	return gateway, nil
}

var _ contracts.ModelMetadataService = (*Engine)(nil)

func (e *Engine) LookupModelMetadata(ctx context.Context, query modelcatalog.Query) (modelcatalog.Metadata, error) {
	e.mu.Lock()
	err := e.checkLocked(ctx)
	e.mu.Unlock()
	if err != nil {
		return modelcatalog.Metadata{}, err
	}
	return e.catalog.Lookup(ctx, query)
}
