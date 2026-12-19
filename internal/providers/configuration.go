package providers

import (
	"errors"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/reorder"
)

func index(configs []model.Provider, id string) int {
	return slices.IndexFunc(configs, func(p model.Provider) bool { return p.ID == id })
}

func version(configs []model.Provider, id string, expected uint64) (int, error) {
	i := index(configs, id)
	var current uint64
	if i >= 0 {
		p := configs[i]
		current = contracts.ProviderConfigurationVersion(p, p.APIKey != "")
	}
	if current != expected {
		return -1, contracts.ErrProviderConfigurationChanged
	}
	return i, nil
}

func Save(configs []model.Provider, input contracts.ProviderInput, expected uint64) ([]model.Provider, error) {
	p := model.CloneProvider(input.Provider)
	i, err := version(configs, p.ID, expected)
	if err != nil {
		return nil, err
	}
	p.KeyRevision = 0
	if i < 0 {
		return append(slices.Clip(configs), p), nil
	}
	current := configs[i]
	p.KeyRevision = input.SavedKeyRevision(current.KeyRevision, current.APIKey != "")
	if input.PreserveKey {
		if input.Remote && current.APIKey != "" && (current.BaseURL != p.BaseURL || current.Protocol != p.Protocol) {
			return nil, errors.New("replace or remove the saved API key before changing the provider address or protocol")
		}
		p.APIKey = current.APIKey
	}
	result := slices.Clone(configs)
	result[i] = p
	return result, nil
}

func Delete(configs []model.Provider, id string, expected uint64) ([]model.Provider, error) {
	i, err := version(configs, id, expected)
	if err != nil || i < 0 {
		return nil, contracts.ErrProviderConfigurationChanged
	}
	return slices.Delete(slices.Clone(configs), i, i+1), nil
}

func Reorder(configs []model.Provider, command contracts.ReorderProvider) ([]model.Provider, error) {
	in := command.Reorder
	if command.Action == contracts.MoveProvider {
		return reorder.Move(configs, in.SourceID, in.TargetID, in.After, func(p model.Provider) string { return p.ID })
	}
	i := index(configs, in.ProviderID)
	if i < 0 {
		return nil, errors.New("provider no longer exists")
	}
	updated, err := reorder.Move(configs[i].Models, in.SourceID, in.TargetID, in.After, func(m model.Model) string { return m.ID })
	if err != nil {
		return nil, err
	}
	result := slices.Clone(configs)
	result[i].Models = updated
	return result, nil
}

// Disabling a model is reversible. Only a removed model resets a saved selection.
func ResetRemovedModels(settings *contracts.Settings, id string, previous, next []model.Provider) error {
	i := index(previous, id)
	if i < 0 {
		return nil
	}
	removed := make(map[string]bool)
	for _, m := range previous[i].Models {
		removed[id+"/"+m.ID] = true
	}
	if j := index(next, id); j >= 0 {
		for _, m := range next[j].Models {
			delete(removed, id+"/"+m.ID)
		}
	}
	changed := false
	for i := range settings.Subagents {
		p := &settings.Subagents[i]
		if p.Model != nil && removed[p.Model.ModelID] {
			p.Model, p.ModelSet, p.ModelSource = nil, true, contracts.SubagentModelSourceSettings
			changed = true
		}
	}
	if changed {
		return settings.AdvanceRevision()
	}
	return nil
}

func Resolve(providers []model.Provider, key string) (model.Provider, model.Model, error) {
	for _, provider := range providers {
		if !provider.Ready() {
			continue
		}
		for _, m := range provider.Models {
			if m.Disabled {
				continue
			}
			if provider.ID+"/"+m.ID == key {
				return provider, m, nil
			}
		}
	}
	return model.Provider{}, model.Model{}, errors.New("configure a provider and select a model in Settings")
}

func Preferred(configs []model.Provider, picker contracts.ModelPickerSettings) (contracts.ModelSelection, error) {
	remembered := picker.Selections[picker.ProviderID]
	if remembered.ModelID != "" {
		if _, m, err := Resolve(configs, remembered.ModelID); err == nil {
			if _, err = m.ResolveEffort(remembered.Reasoning); err != nil {
				remembered.Reasoning = ""
			}
			return remembered, nil
		}
	}
	var first string
	for _, p := range configs {
		if !p.Ready() {
			continue
		}
		for _, m := range p.Models {
			if m.Disabled {
				continue
			}
			id := p.ID + "/" + m.ID
			if p.ID == picker.ProviderID {
				return contracts.ModelSelection{ModelID: id}, nil
			}
			if first == "" {
				first = id
			}
			break
		}
	}
	if first == "" {
		return contracts.ModelSelection{}, errors.New("configure a provider and select a model in Settings")
	}
	return contracts.ModelSelection{ModelID: first}, nil
}
