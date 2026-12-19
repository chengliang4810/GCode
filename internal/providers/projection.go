package providers

import (
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func (p *Probes) results(config model.Provider) []contracts.ModelCheck {
	var results []contracts.ModelCheck
	for _, m := range config.Models {
		if c := p.checks[config.ID+"/"+m.ID]; c != nil {
			results = append(results, c.result)
		}
	}
	return contracts.CloneModelChecks(results)
}

func (p *Probes) models(id string) *contracts.ModelFetch {
	l := p.lists[id]
	if l == nil {
		return nil
	}
	return contracts.CloneModelFetch(&l.result)
}

func (p *Probes) Project(state *contracts.Snapshot, configs []model.Provider) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state.CustomProviders = nil
	choices := Choices(configs)
	state.Models, state.Providers = choices.Models, choices.Providers
	for _, config := range configs {
		public := model.CloneProvider(config)
		public.APIKey = ""
		state.CustomProviders = append(state.CustomProviders, contracts.ProviderConfiguration{Provider: public, HasAPIKey: config.APIKey != "", ModelChecks: p.results(config), ModelFetch: p.models(config.ID)})
	}
}

func Choices(configs []model.Provider) contracts.ModelChoices {
	var state contracts.ModelChoices
	for _, config := range configs {
		provider := contracts.Provider{ID: config.ID, Name: config.Name, Logo: config.Logo, Enabled: !config.Disabled, Status: "ready"}
		ready := config.Ready()
		if config.Disabled {
			provider.Status = "disabled"
		} else if !ready {
			provider.Status = "incomplete"
		}
		for _, m := range config.Models {
			if !ready || m.Disabled {
				continue
			}
			key := config.ID + "/" + m.ID
			levels := make([]string, 0, len(m.ReasoningLevels))
			for _, level := range m.ReasoningLevels {
				levels = append(levels, model.ReasoningLabel(level))
			}
			state.Models = append(state.Models, contracts.Model{ID: key, ProviderID: config.ID, Label: m.ID, ContextLimit: m.ContextWindow, ReasoningLevels: levels})
			provider.Models = append(provider.Models, key)
		}
		state.Providers = append(state.Providers, provider)
	}
	return state
}
