package engine

import (
	"context"
	"errors"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/providerlogo"
	"gcode/internal/reorder"
)

func (e *Engine) ProviderConfigurations(ctx context.Context) ([]contracts.ProviderConfiguration, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return nil, err
	}
	return contracts.CloneProviderConfigurations(e.state.CustomProviders), nil
}

var _ contracts.ProviderKeyService = (*Engine)(nil)

// RevealProviderKey returns the stored credential for one explicit reveal. The
// caller owns the plaintext result and must not persist or publish it.
func (e *Engine) RevealProviderKey(ctx context.Context, id string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return "", err
	}
	for _, provider := range e.providers {
		if provider.ID == id {
			return provider.APIKey, nil
		}
	}
	return "", errors.New("provider not found")
}

var _ contracts.ProviderLogoService = (*Engine)(nil)

func (e *Engine) FetchProviderLogo(ctx context.Context, baseURL string) (string, error) {
	e.mu.Lock()
	err := e.checkLocked(ctx)
	e.mu.Unlock()
	if err != nil {
		return "", err
	}
	return providerlogo.Fetch(ctx, baseURL)
}

func (e *Engine) reorderProvidersLocked(command contracts.ReorderProvider) error {
	input := command.Reorder
	if command.Action == contracts.MoveProvider {
		providers, err := reorder.Move(e.providers, input.SourceID, input.TargetID, input.After,
			func(provider model.Provider) string { return provider.ID })
		if err != nil {
			return err
		}
		e.providers = providers
	} else {
		index := -1
		for i, provider := range e.providers {
			if provider.ID == input.ProviderID {
				index = i
				break
			}
		}
		if index < 0 {
			return errors.New("provider no longer exists")
		}
		models, err := reorder.Move(e.providers[index].Models, input.SourceID, input.TargetID, input.After,
			func(config model.Model) string { return config.ID })
		if err != nil {
			return err
		}
		// The transaction's backup retains the original model slice on save failure.
		e.providers[index].Models = models
	}
	e.refreshProvidersLocked()
	return nil
}
