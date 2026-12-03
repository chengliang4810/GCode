package contracts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

// ProviderConfigurationVersion identifies the editable public configuration.
// The credential's value never participates in the version.
func ProviderConfigurationVersion(provider model.Provider, hasAPIKey bool) string {
	provider.APIKey = ""
	data, _ := json.Marshal(struct {
		Provider model.Provider
		HasKey   bool
	}{provider, hasAPIKey})
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}
