package providers

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

type Probes struct {
	client  *model.Client
	changed func()
	mu      sync.Mutex
	jobs    sync.WaitGroup
	checks  map[string]*check
	lists   map[string]*listing
}

type check struct {
	cancel context.CancelFunc
	result contracts.ModelCheck
}

type listing struct {
	cancel context.CancelFunc
	result contracts.ModelFetch
}

func NewProbes(client *model.Client, changed func()) *Probes {
	return &Probes{client: client, changed: changed, checks: make(map[string]*check), lists: make(map[string]*listing)}
}

func (p *Probes) Wait() { p.jobs.Wait() }

func (p *Probes) Invalidate(providerID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for key, c := range p.checks {
		if c.result.ProviderID == providerID {
			c.cancel()
			delete(p.checks, key)
		}
	}
	if l := p.lists[providerID]; l != nil {
		l.cancel()
		delete(p.lists, providerID)
	}
}

func (p *Probes) Check(ctx context.Context, configs []model.Provider, key string, bind func(model.Provider, model.Model) (*model.Gateway, error)) error {
	var provider model.Provider
	index := -1
	for _, candidate := range configs {
		index = slices.IndexFunc(candidate.Models, func(m model.Model) bool { return candidate.ID+"/"+m.ID == key })
		if index >= 0 {
			provider = model.CloneProvider(candidate)
			break
		}
	}
	if index < 0 {
		return errors.New("configured model not found")
	}
	if provider.Disabled {
		return errors.New("enable the provider before testing its model")
	}
	selected := &provider.Models[index]
	if selected.Disabled {
		return errors.New("enable the model before testing it")
	}
	if selected.MaxOutput == 0 || selected.MaxOutput > 64 {
		selected.MaxOutput = 64
	}
	gateway, err := bind(provider, *selected)
	if err != nil {
		return err
	}
	effort := ""
	if levels := selected.ReasoningLevels; len(levels) > 0 {
		effort = levels[0]
		if slices.Contains(levels, "none") {
			effort = "none"
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if prev := p.checks[key]; prev != nil && prev.result.FinishedAt == nil {
		return errors.New("this model is already being tested")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	c := &check{cancel: cancel, result: contracts.ModelCheck{ProviderID: provider.ID, ModelID: key, State: "testing", StartedAt: time.Now()}}
	p.checks[key] = c
	p.jobs.Go(func() {
		defer cancel()
		result, err := gateway.Stream(ctx, model.Request{History: []model.Message{{Role: "user", Text: "Reply only OK."}}, Effort: effort}, func(model.Delta) error { return nil })
		if err == nil && (len(result.Message.Calls) > 0 || strings.TrimSpace(result.Message.Text) == "") {
			err = errors.New("model test returned no text response")
		}
		p.mu.Lock()
		if p.checks[key] != c {
			p.mu.Unlock()
			return
		}
		c.result.State = "ready"
		finished := time.Now()
		c.result.FinishedAt = &finished
		if u := result.Usage; u.Known || u.Input != 0 || u.Output != 0 || u.Cached != 0 {
			c.result.Usage = &u
		}
		if err != nil {
			c.result.State, c.result.Error = "error", modelCheckError(err)
		}
		p.mu.Unlock()
		p.changed()
	})
	return nil
}

func (p *Probes) Fetch(ctx context.Context, configs []model.Provider, id string) error {
	i := slices.IndexFunc(configs, func(v model.Provider) bool { return v.ID == id })
	if i < 0 {
		return errors.New("configured provider not found")
	}
	provider := model.CloneProvider(configs[i])
	if provider.Disabled {
		return errors.New("enable the provider before listing its models")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if prev := p.lists[id]; prev != nil && prev.result.FinishedAt == nil {
		return errors.New("this provider is already being fetched")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	l := &listing{cancel: cancel, result: contracts.ModelFetch{ProviderID: id, State: "fetching", StartedAt: time.Now()}}
	p.lists[id] = l
	p.jobs.Go(func() {
		defer cancel()
		models, err := p.client.ListModels(ctx, provider)
		if provider.APIKey != "" {
			models = slices.DeleteFunc(models, func(key string) bool { return strings.Contains(key, provider.APIKey) })
		}
		p.mu.Lock()
		if p.lists[id] != l {
			p.mu.Unlock()
			return
		}
		finished := time.Now()
		l.result.FinishedAt = &finished
		if err != nil {
			l.result.State, l.result.Error = "error", modelFetchError(err)
		} else {
			l.result.State, l.result.Models = "ready", models
			if len(models) == 0 {
				l.result.Error = "The provider returned no models."
			}
		}
		p.mu.Unlock()
		p.changed()
	})
	return nil
}

func modelCheckError(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "Model test timed out."
	case errors.Is(err, context.Canceled):
		return "Model test was canceled."
	}
	var providerErr *model.ProviderError
	if errors.As(err, &providerErr) {
		return providerErr.Error()
	}
	return "Model returned an invalid or incomplete response."
}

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
