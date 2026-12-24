package host

import (
	"context"
	"gcode/internal/contracts"
	"gcode/internal/model"
	registry "gcode/internal/providers"
)

type modelTarget struct {
	provider model.Provider
	model    model.Model
	effort   string
}

func (t modelTarget) key() string { return t.provider.ID + "/" + t.model.ID }

func concreteTarget(providers []model.Provider, key, reasoning string) (modelTarget, error) {
	p, selected, err := registry.Resolve(providers, key)
	if err != nil {
		return modelTarget{}, err
	}
	effort, err := selected.ResolveEffort(reasoning)
	return modelTarget{provider: p, model: selected, effort: effort}, err
}

// bindModelLocked applies host-owned policy to every model consumer, including
// naming, compaction, hook models, subagents and provider checks.
func (e *Host) bindModelLocked(provider model.Provider, selected model.Model) (*model.Gateway, error) {
	gateway, err := e.client.Bind(provider, selected)
	if err != nil {
		return nil, err
	}
	if e.state.Settings.General.RecordModelWire {
		gateway.DiagnosticSecrets = e.diagnosticSecretsLocked()
		gateway.Recorder = e.storage
	}
	return gateway, nil
}

var _ contracts.ModelMetadataService = (*Host)(nil)

func (e *Host) LookupModelMetadata(ctx context.Context, query contracts.ModelQuery) (contracts.ModelMetadata, error) {
	e.mu.Lock()
	err := e.checkLocked(ctx)
	e.mu.Unlock()
	if err != nil {
		return contracts.ModelMetadata{}, err
	}
	return e.catalog.Lookup(ctx, query)
}
