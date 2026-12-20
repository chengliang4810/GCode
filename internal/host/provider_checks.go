package host

import (
	"context"

	"gcode/internal/contracts"
)

func (e *Host) probesChanged() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.closed {
		e.publishProvidersLocked()
	}
}

func (e *Host) publishProvidersLocked() {
	e.refreshProvidersLocked()
	e.publishLocked(contracts.Event{Kind: contracts.EventProvidersChanged})
}

func (e *Host) TestProvider(ctx context.Context, command contracts.TestProvider) error {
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

func (e *Host) FetchProviderModels(ctx context.Context, command contracts.FetchProviderModels) error {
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
