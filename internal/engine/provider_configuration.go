package engine

import (
	"context"

	"gcode/internal/contracts"
)

func (e *Engine) ProviderConfigurations(ctx context.Context) ([]contracts.ProviderConfiguration, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return nil, err
	}
	return contracts.CloneProviderConfigurations(e.state.CustomProviders), nil
}
