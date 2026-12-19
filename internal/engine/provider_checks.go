package engine

import (
	"context"

	"gcode/internal/contracts"
)

func (e *Engine) probesChanged() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.closed {
		e.publishProvidersLocked()
	}
}

func (e *Engine) publishProvidersLocked() {
	e.refreshProvidersLocked()
	e.publishLocked(contracts.Event{Kind: contracts.EventProvidersChanged})
}

func (e *Engine) TestProvider(ctx context.Context, command contracts.TestProvider) error {
	if err := command.Validate(); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	if err := e.probes.Check(e.background, e.providers, command.ID, e.bindModelLocked); err != nil {
		return err
	}
	e.publishProvidersLocked()
	return nil
}

func (e *Engine) FetchProviderModels(ctx context.Context, command contracts.FetchProviderModels) error {
	if err := command.Validate(); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	if err := e.probes.Fetch(e.background, e.providers, command.ID); err != nil {
		return err
	}
	e.publishProvidersLocked()
	return nil
}
