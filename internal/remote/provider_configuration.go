package remote

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"gcode/internal/contracts"
)

type deviceScopeKey struct{}

func requestDeviceScope(r *http.Request) Scope {
	scope, _ := r.Context().Value(deviceScopeKey{}).(Scope)
	return scope
}

// ProviderConfigurations is a read-only projection of the host's model settings.
type ProviderConfigurations struct {
	Providers []contracts.ProviderConfiguration `json:"providers"`
	CanManage bool                              `json:"canManage"`
}

func (s Server) providerConfigurationHandlers(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/provider-configurations", func(w http.ResponseWriter, r *http.Request) {
		service, ok := s.Core.(contracts.ProviderConfigurationService)
		if !ok {
			http.Error(w, "provider configurations unavailable", http.StatusNotImplemented)
			return
		}
		providers, err := service.ProviderConfigurations(r.Context())
		if err != nil {
			http.Error(w, "provider configurations unavailable", http.StatusServiceUnavailable)
			return
		}
		for i := range providers {
			providers[i].Provider.APIKey = ""
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, ProviderConfigurations{Providers: providers, CanManage: Allows(requestDeviceScope(r), ScopeAdmin)})
	})
}

func (c *Client) ProviderConfigurations(ctx context.Context) (ProviderConfigurations, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	response, err := c.request(ctx, http.MethodGet, "/v1/provider-configurations", nil)
	if err != nil {
		return ProviderConfigurations{}, err
	}
	defer response.Body.Close()
	var result ProviderConfigurations
	err = json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&result)
	return result, err
}
