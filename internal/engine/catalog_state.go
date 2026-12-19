package engine

import (
	"context"
	"errors"
	"reflect"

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

func (e *Engine) RefreshModelCatalog(ctx context.Context, request contracts.RefreshModelCatalog) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	if request.ProjectID != "" {
		for i, p := range e.state.Projects {
			if p.ID == request.ProjectID {
				e.applyProjectChoicesLocked(i, e.projectChoicesLocked(p.Path))
				return nil
			}
		}
		return errors.New("project not found")
	}
	e.catalog.Request(e.background)
	e.publishCatalogLocked()
	return nil
}

func (e *Engine) applyProjectChoicesLocked(index int, choices *contracts.ModelChoices) {
	p := &e.state.Projects[index]
	if reflect.DeepEqual(p.ModelChoices, choices) {
		return
	}
	p.ModelChoices = choices
	e.publishLocked(contracts.Event{Kind: contracts.EventProjectModelsChanged, ResourceID: p.ID})
}
