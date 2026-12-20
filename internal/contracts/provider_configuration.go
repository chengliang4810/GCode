package contracts

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"slices"

	"gcode/internal/model"
)

var ErrProviderConfigurationChanged = errors.New("provider settings changed on the host")

func CloneProviderConfigurations(providers []ProviderConfiguration) []ProviderConfiguration {
	providers = slices.Clone(providers)
	for i := range providers {
		providers[i].Provider = model.CloneProvider(providers[i].Provider)
		providers[i].ModelChecks = CloneModelChecks(providers[i].ModelChecks)
		providers[i].ModelFetch = CloneModelFetch(providers[i].ModelFetch)
	}
	return providers
}

// ProviderConfigurationService reads the configured providers and their latest
// test results without loading conversation state.
type ProviderConfigurationService interface {
	ProviderConfigurations(context.Context) ([]ProviderConfiguration, error)
}

// Replacing or clearing an existing secret advances the host-owned revision.
// A first key is already distinguished by HasAPIKey. Never derive a public
// version from the credential itself or trust a revision from the incoming body.
func (p *ProviderInput) SavedKeyRevision(previous uint64, hadKey bool) uint64 {
	if hadKey && !p.PreserveKey {
		return previous + 1
	}
	return previous
}

// ProviderConfigurationVersion identifies the editable public configuration.
// The credential's value never participates. SaveProvider.Version == 0 is create-only.
func ProviderConfigurationVersion(provider model.Provider, hasAPIKey bool) uint64 {
	provider.APIKey = ""
	data, _ := json.Marshal(struct {
		Provider model.Provider
		HasKey   bool
	}{provider, hasAPIKey})
	digest := sha256.Sum256(data)
	return max(1, binary.LittleEndian.Uint64(digest[:8]))
}

func (c ProviderConfiguration) FetchingModels() bool {
	return c.ModelFetch != nil && c.ModelFetch.State == "fetching"
}

func (c ProviderConfiguration) CanFetchModels() bool {
	return !c.FetchingModels() && c.Provider.ValidateForRequest() == nil
}

func (c ProviderConfiguration) ModelCheck(id string) ModelCheck {
	key := c.Provider.ID + "/" + id
	for _, check := range c.ModelChecks {
		if check.ModelID == key {
			return check
		}
	}
	return ModelCheck{}
}
