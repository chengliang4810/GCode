package contracts

import (
	"maps"
	"slices"
	"time"
)

// PluginState is the public host projection. Configuration values and Git
// credentials belong to the host and are never broadcast in snapshots.
type PluginState struct {
	Marketplaces []PluginMarketplace `json:"marketplaces"`
	Catalog      []PluginCatalogItem `json:"catalog"`
	Installed    []InstalledPlugin   `json:"installed"`
	Operations   []PluginOperation   `json:"operations"`
}

type PluginMarketplace struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Source      string    `json:"source"`
	Kind        string    `json:"kind"`
	Ref         string    `json:"ref,omitempty"`
	Builtin     bool      `json:"builtin"`
	State       string    `json:"state"`
	Error       string    `json:"error,omitempty"`
	PluginCount int       `json:"pluginCount"`
	UpdatedAt   time.Time `json:"updatedAt,omitempty"`
}

type PluginCatalogItem struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Marketplace string        `json:"marketplace"`
	Description string        `json:"description"`
	Version     string        `json:"version,omitempty"`
	Author      string        `json:"author,omitempty"`
	Category    string        `json:"category,omitempty"`
	Homepage    string        `json:"homepage,omitempty"`
	Components  []string      `json:"components,omitempty"`
	Issues      []PluginIssue `json:"issues,omitempty"`
}

type InstalledPlugin struct {
	ID                string              `json:"id"`
	CatalogID         string              `json:"catalogId"`
	Name              string              `json:"name"`
	Marketplace       string              `json:"marketplace"`
	Version           string              `json:"version,omitempty"`
	Commit            string              `json:"commit,omitempty"`
	Enabled           bool                `json:"enabled"`
	Path              string              `json:"path"`
	Components        []string            `json:"components"`
	ManagedComponents []PluginComponent   `json:"managedComponents"`
	Issues            []PluginIssue       `json:"issues"`
	Config            []PluginConfigField `json:"config"`
}

// PluginComponent is the display metadata and saved preference for an installed component.
// The parent plugin's Enabled flag takes precedence over Disabled.
type PluginComponent struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Disabled    bool   `json:"disabled"`
}

// PluginIssue retains the location separately so clients can translate the
// diagnostic message without parsing a formatted error string.
type PluginIssue struct {
	Component string `json:"component,omitempty"`
	Path      string `json:"path,omitempty"`
	Message   string `json:"message"`
}

type PluginConfigField struct {
	Key         string   `json:"key"`
	Type        string   `json:"type"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Required    bool     `json:"required"`
	Sensitive   bool     `json:"sensitive"`
	Multiple    bool     `json:"multiple"`
	Options     []string `json:"options,omitempty"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	// DefaultConfigured describes a usable default without exposing its value.
	DefaultConfigured bool `json:"defaultConfigured"`
	Saved             bool `json:"saved"`
	Configured        bool `json:"configured"`
}

type PluginOperation struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	TargetID   string    `json:"targetId"`
	State      string    `json:"state"`
	Error      string    `json:"error,omitempty"`
	StartedAt  time.Time `json:"startedAt"`
	FinishedAt time.Time `json:"finishedAt,omitempty"`
}

type PluginMarketplaceInput struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Source string `json:"source"`
	Kind   string `json:"kind"`
	Ref    string `json:"ref,omitempty"`
}

type PluginInstallInput struct {
	Marketplace string `json:"marketplace"`
	Name        string `json:"name"`
}

type PluginInput struct {
	Marketplace      *PluginMarketplaceInput `json:"marketplace,omitempty"`
	Install          *PluginInstallInput     `json:"install,omitempty"`
	Configuration    map[string]string       `json:"configuration,omitempty"`
	RemoveConfigKeys []string                `json:"removeConfigKeys,omitempty"`
}

func (s PluginState) Clone() PluginState {
	s.Marketplaces = slices.Clone(s.Marketplaces)
	s.Catalog = slices.Clone(s.Catalog)
	for i := range s.Catalog {
		s.Catalog[i].Components = slices.Clone(s.Catalog[i].Components)
		s.Catalog[i].Issues = slices.Clone(s.Catalog[i].Issues)
	}
	s.Installed = slices.Clone(s.Installed)
	for i := range s.Installed {
		s.Installed[i].Components = slices.Clone(s.Installed[i].Components)
		s.Installed[i].ManagedComponents = slices.Clone(s.Installed[i].ManagedComponents)
		s.Installed[i].Issues = slices.Clone(s.Installed[i].Issues)
		s.Installed[i].Config = slices.Clone(s.Installed[i].Config)
		for j := range s.Installed[i].Config {
			field := &s.Installed[i].Config[j]
			field.Options = slices.Clone(field.Options)
			field.Min = copyPointer(field.Min)
			field.Max = copyPointer(field.Max)
		}
	}
	s.Operations = slices.Clone(s.Operations)
	return s
}

func (p *PluginInput) Clone() *PluginInput {
	if p == nil {
		return nil
	}
	c := *p
	c.Marketplace = copyPointer(p.Marketplace)
	c.Install = copyPointer(p.Install)
	c.Configuration = maps.Clone(p.Configuration)
	c.RemoveConfigKeys = slices.Clone(p.RemoveConfigKeys)
	return &c
}
