package profile

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

type Config struct {
	Settings  contracts.Settings
	Providers []model.Provider
}

type credentials struct {
	Providers map[string]providerSecret `json:"providers,omitempty"`
	WebSearch searchSecret              `json:"webSearch,omitzero"`
	Hooks     map[string]hookSecret     `json:"hooks,omitempty"`
}

type providerSecret struct {
	Protocol model.Protocol `json:"protocol"`
	BaseURL  string         `json:"baseUrl"`
	Key      string         `json:"key"`
}

type searchSecret struct {
	Endpoint string `json:"endpoint"`
	Token    string `json:"token"`
}

type hookSecret struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

func Load(store *storage.Store) (Config, error) {
	cfg := Config{Settings: contracts.DefaultSettings()}
	var secrets credentials
	for _, file := range []struct {
		name string
		data any
	}{
		{"settings.json", &cfg.Settings}, {"models.json", &cfg.Providers}, {"credentials.json", &secrets},
	} {
		if err := store.Load(file.name, file.data); err != nil && !errors.Is(err, os.ErrNotExist) {
			return Config{}, fmt.Errorf("load %s: %w", file.name, err)
		}
	}
	cfg.Settings.Normalize()
	seen := make(map[string]bool)
	for i := range cfg.Providers {
		p := &cfg.Providers[i]
		if p.APIKey != "" {
			return Config{}, errors.New("store provider keys in credentials.json")
		}
		if err := p.Validate(); err != nil {
			return Config{}, fmt.Errorf("models.json: %w", err)
		}
		if seen[p.ID] {
			return Config{}, fmt.Errorf("duplicate provider %q", p.ID)
		}
		seen[p.ID] = true
		if key, ok := secrets.Providers[p.ID]; ok && p.BaseURL == key.BaseURL && p.Protocol == key.Protocol {
			p.APIKey = key.Key
		}
	}
	search := &cfg.Settings.General.WebSearch
	search.HasToken = false
	if search.Token != "" {
		return Config{}, errors.New("store web search credentials in credentials.json")
	}
	if search.Endpoint == secrets.WebSearch.Endpoint {
		search.Token = secrets.WebSearch.Token
	}
	for i := range cfg.Settings.Hooks {
		h := &cfg.Settings.Hooks[i]
		h.HasHeaders = false
		if len(h.Headers) > 0 {
			return Config{}, errors.New("store hook headers in credentials.json")
		}
		if secret, ok := secrets.Hooks[h.ID]; ok && secret.URL == h.URL {
			h.Headers = secret.Headers
		}
	}
	return cfg, cfg.Settings.Validate()
}

func (c Config) split() (contracts.Settings, []model.Provider, credentials) {
	s, p := c.Settings, slices.Clone(c.Providers)
	s.Hooks = slices.Clone(s.Hooks)
	secrets := credentials{Providers: make(map[string]providerSecret), Hooks: make(map[string]hookSecret)}
	for i, h := range s.Hooks {
		if len(h.Headers) > 0 {
			secrets.Hooks[h.ID] = hookSecret{h.URL, h.Headers}
			s.Hooks[i].Headers = nil
		}
	}
	for i, v := range p {
		if v.APIKey != "" {
			secrets.Providers[v.ID] = providerSecret{v.Protocol, v.BaseURL, v.APIKey}
			p[i].APIKey = ""
		}
	}
	search := &s.General.WebSearch
	if search.Token != "" {
		secrets.WebSearch = searchSecret{search.Endpoint, search.Token}
		search.Token = ""
	}
	return s, p, secrets
}

func Save(store *storage.Store, before, after Config) error {
	s0, p0, c0 := before.split()
	s1, p1, c1 := after.split()
	type change struct {
		name     string
		from, to any
	}
	files := []change{{"credentials.json", c0, c1}, {"models.json", p0, p1}, {"settings.json", s0, s1}}
	var written []change
	for _, f := range files {
		if reflect.DeepEqual(f.from, f.to) {
			continue
		}
		err := store.Save(f.name, f.to)
		if err == nil || errors.Is(err, storage.ErrReplacementNotSynced) {
			written = append(written, f)
		}
		if err != nil {
			for _, prior := range slices.Backward(written) {
				err = errors.Join(err, store.Save(prior.name, prior.from))
			}
			return fmt.Errorf("save %s: %w", f.name, err)
		}
	}
	return nil
}
