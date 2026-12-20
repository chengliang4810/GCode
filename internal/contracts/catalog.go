package contracts

import "slices"

type ModelCatalogStatus string

const (
	CatalogReady    ModelCatalogStatus = "ready"
	CatalogLoading  ModelCatalogStatus = "loading"
	CatalogError    ModelCatalogStatus = "error"
	CatalogEmpty    ModelCatalogStatus = "empty"
	CatalogNoAgents ModelCatalogStatus = "noAgents"
)

type ModelCatalogState struct {
	State ModelCatalogStatus `json:"state"`
	Error string             `json:"error,omitempty"`
}

type ModelChoices struct {
	Providers []Provider `json:"providers,omitempty"`
	Models    []Model    `json:"models,omitempty"`
	Error     string     `json:"error,omitempty"`
}

func (s *Snapshot) ChoicesFor(projectID string) ModelChoices {
	if projectID != "" {
		for _, project := range s.Projects {
			if project.ID == projectID && project.ModelChoices != nil {
				return *project.ModelChoices
			}
		}
	}
	return ModelChoices{Models: s.Models, Providers: s.Providers}
}

func (v ModelChoices) Clone() ModelChoices {
	v.Models = slices.Clone(v.Models)
	for i := range v.Models {
		v.Models[i].ReasoningLevels = slices.Clone(v.Models[i].ReasoningLevels)
	}
	v.Providers = slices.Clone(v.Providers)
	for i := range v.Providers {
		v.Providers[i].Models = slices.Clone(v.Providers[i].Models)
	}

	return v
}

func (s *Snapshot) HasSessionModel(sessionID string) bool {
	i := s.SessionIndex(sessionID)
	if i < 0 {
		return false
	}
	session := s.Sessions[i]
	return ModelByID(s.ChoicesFor(session.ProjectID).Models, session.ModelID).ID != ""
}

func ModelByID(models []Model, id string) Model {
	for _, m := range models {
		if m.ID == id {
			return m
		}
	}
	return Model{}
}

func (v ModelChoices) Preferred(picker ModelPickerSettings) ModelSelection {
	previous := picker.Selections[picker.ProviderID]
	var first, preferred ModelSelection
	for _, provider := range v.Providers {
		if !provider.Enabled {
			continue
		}
		for _, entry := range v.Models {
			if entry.ProviderID != provider.ID {
				continue
			}
			if first.ModelID == "" {
				first.ModelID = entry.ID
			}
			if provider.ID != picker.ProviderID {
				break
			}
			if preferred.ModelID == "" {
				preferred.ModelID = entry.ID
			}
			if entry.ID == previous.ModelID {
				if !slices.Contains(entry.ReasoningLevels, previous.Reasoning) {
					previous.Reasoning = ""
				}
				return previous
			}
		}
	}
	if preferred.ModelID != "" {
		return preferred
	}
	return first
}
