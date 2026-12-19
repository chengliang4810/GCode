package engine

import (
	"context"

	"gcode/internal/contracts"
)

func (e *Engine) catalogChanged() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	e.publishCatalogLocked()
}

func (e *Engine) publishCatalogLocked() {
	next := e.catalog.State(len(e.state.Models) > 0)
	if next != e.state.ModelCatalog {
		e.state.ModelCatalog = next
		e.publishLocked(contracts.Event{Kind: contracts.EventCatalogChanged})
	}
}

func (e *Engine) RefreshModelCatalog(ctx context.Context, _ contracts.RefreshModelCatalog) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	e.catalog.Request(e.background)
	e.publishCatalogLocked()
	return nil
}
