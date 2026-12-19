package profile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"gcode/internal/contracts"
	"gcode/internal/providers"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"gcode/internal/model"
)

type projectSettings struct {
	General struct {
		Shell               *string `json:"shell"`
		ThreadNamingModel   *string `json:"threadNamingModel"`
		SubagentConcurrency *int    `json:"subagentConcurrency"`
		WebSearch           struct {
			Enabled *bool `json:"enabled"`
		} `json:"webSearch"`
	} `json:"general"`
}

func (base Config) Project(cwd string) (Config, error) {
	if cwd == "" {
		return base, nil
	}
	dir := filepath.Join(cwd, ".gcode")
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return base, nil
	}
	if err != nil {
		return Config{}, err
	}
	if !info.IsDir() {
		return Config{}, fmt.Errorf("%s must be a directory", dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Config{}, err
	}
	defer root.Close()
	var settings projectSettings
	var providers []model.Provider
	var keys credentials
	for _, item := range []struct {
		name string
		dst  any
	}{
		{"settings.json", &settings}, {"models.json", &providers}, {"credentials.json", &keys},
	} {
		if err := readProjectFile(root, item.name, item.dst); err != nil {
			return Config{}, fmt.Errorf("%s: %w", filepath.Join(dir, item.name), err)
		}
	}
	g, override := &base.Settings.General, settings.General
	if override.Shell != nil {
		g.Shell = *override.Shell
	}
	if override.ThreadNamingModel != nil {
		g.ThreadNamingModel = strings.TrimSpace(*override.ThreadNamingModel)
		if g.ThreadNamingModel == "" {
			return Config{}, errors.New("threadNamingModel must be a model ID, current-model, or first-message")
		}
	}
	if override.SubagentConcurrency != nil {
		if *override.SubagentConcurrency < 1 {
			return Config{}, errors.New("project subagentConcurrency must be positive")
		}
		g.SubagentConcurrency = *override.SubagentConcurrency
	}
	if override.WebSearch.Enabled != nil {
		g.WebSearch.Enabled = *override.WebSearch.Enabled
	}
	if err := base.Settings.Validate(); err != nil {
		return Config{}, err
	}
	if len(providers) == 0 && len(keys.Providers) == 0 {
		return base, nil
	}
	base.Providers = slices.Clone(base.Providers)
	seen := map[string]bool{}
	for _, p := range providers {
		if p.APIKey != "" {
			return Config{}, errors.New("store project keys in .gcode/credentials.json")
		}
		if err := p.Validate(); err != nil {
			return Config{}, fmt.Errorf("project models.json: %w", err)
		}
		if seen[p.ID] {
			return Config{}, fmt.Errorf("duplicate project provider %q", p.ID)
		}
		seen[p.ID] = true
		i := slices.IndexFunc(base.Providers, func(entry model.Provider) bool { return p.ID == entry.ID })
		if i < 0 {
			base.Providers = append(base.Providers, p)
			continue
		}
		old := base.Providers[i]
		if old.BaseURL != p.BaseURL || old.Protocol != p.Protocol {
			return Config{}, fmt.Errorf("project provider %q needs a distinct ID for a different endpoint", p.ID)
		}
		base.Providers[i] = p
	}
	for i, p := range base.Providers {
		if secret, ok := keys.Providers[p.ID]; ok && secret.BaseURL == p.BaseURL && secret.Protocol == p.Protocol {
			base.Providers[i].APIKey = secret.Key
		}
	}
	return base, nil
}

func readProjectFile(root *os.Root, name string, dst any) error {
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	const limit = 4 << 20
	if !info.Mode().IsRegular() || info.Size() > limit {
		return errors.New("expected a regular configuration file up to 4 MiB")
	}
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return err
	}
	if len(data) > limit {
		return errors.New("configuration file exceeds 4 MiB")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("trailing data in configuration file")
	}
	return nil
}

func (base Config) Choices(cwd string) *contracts.ModelChoices {
	cfg, err := base.Project(cwd)
	if err != nil {
		return &contracts.ModelChoices{Error: err.Error()}
	}
	if reflect.DeepEqual(cfg.Providers, base.Providers) {
		return nil
	}
	options := providers.Choices(cfg.Providers)
	return &options
}
