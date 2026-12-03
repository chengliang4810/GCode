package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

const modelFetchTimeout = 30 * time.Second

type modelFetchRun struct {
	cancel context.CancelFunc
}

// startModelFetchLocked accepts a user-requested provider model listing, then
// lets the engine own its lifetime. It reads the configured provider's own
// models endpoint; nothing is added to the configuration automatically.
func (e *Engine) startModelFetchLocked(providerID string) error {
	var provider model.Provider
	found := false
	for _, candidate := range e.providers {
		if candidate.ID == providerID {
			provider = model.CloneProvider(candidate)
			found = true
			break
		}
	}
	if !found {
		return errors.New("configured provider not found")
	}
	if e.modelFetchRuns[providerID] != nil {
		return errors.New("this provider is already being fetched")
	}
	if provider.Disabled {
		return errors.New("enable the provider before listing its models")
	}
	ctx, cancel := context.WithTimeout(e.background, modelFetchTimeout)
	run := &modelFetchRun{cancel: cancel}
	e.modelFetchRuns[providerID] = run
	e.modelFetchResults[providerID] = contracts.ModelFetch{
		ProviderID: providerID, State: "fetching", StartedAt: time.Now(),
	}
	e.refreshProvidersLocked()
	e.publishLocked(contracts.Event{Kind: "providers.changed"})
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer cancel()
		models, callErr := e.client.ListModels(ctx, provider)
		e.mu.Lock()
		defer e.mu.Unlock()
		// Configuration replacement, deletion and shutdown invalidate this request.
		if e.closed || e.modelFetchRuns[providerID] != run {
			return
		}
		delete(e.modelFetchRuns, providerID)
		fetch := e.modelFetchResults[providerID]
		finished := time.Now()
		fetch.FinishedAt = &finished
		if callErr != nil {
			fetch.State = "error"
			fetch.Error = modelFetchError(callErr)
		} else {
			fetch.State = "ready"
			// Upstreams may echo credentials in successful responses as well as errors.
			if provider.APIKey != "" {
				models = slices.DeleteFunc(models, func(id string) bool { return strings.Contains(id, provider.APIKey) })
			}
			fetch.Models = models
			if len(models) == 0 {
				fetch.Error = "The provider returned no models."
			}
		}
		e.modelFetchResults[providerID] = fetch
		e.refreshProvidersLocked()
		e.publishLocked(contracts.Event{Kind: "providers.changed"})
	}()
	return nil
}

// ProviderError already contains bounded diagnostics with credentials redacted.
func modelFetchError(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "Model list request timed out."
	case errors.Is(err, context.Canceled):
		return "Model list request was canceled."
	}
	var providerErr *model.ProviderError
	if errors.As(err, &providerErr) {
		return providerErr.Error()
	}
	return "The provider returned an invalid model list."
}

func (e *Engine) invalidateModelFetchesLocked(providerID string) {
	if run := e.modelFetchRuns[providerID]; run != nil {
		run.cancel()
		delete(e.modelFetchRuns, providerID)
	}
	delete(e.modelFetchResults, providerID)
}

func (e *Engine) providerModelFetchLocked(providerID string) *contracts.ModelFetch {
	fetch, ok := e.modelFetchResults[providerID]
	if !ok {
		return nil
	}
	return contracts.CloneModelFetch(&fetch)
}
