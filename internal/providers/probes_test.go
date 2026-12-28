package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestModelProbeAndResolutionUseFirstSlash(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Model != "b/c" || r.URL.Path != "/first/v1/chat/completions" {
			t.Errorf("model = %q, path = %q, err = %v", input.Model, r.URL.Path, err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"OK\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer site.Close()
	configs := []model.Provider{
		{ID: "a/b", Name: "Invalid", BaseURL: site.URL + "/second", Protocol: model.Chat, Models: []model.Model{{ID: "c"}}},
		{ID: "a", Name: "Valid", BaseURL: site.URL + "/first", Protocol: model.Chat, Models: []model.Model{{ID: "b/c"}}},
	}
	const key = "a/b/c"
	if p, m, err := Resolve(configs, key); err != nil || p.ID != "a" || m.ID != "b/c" {
		t.Errorf("resolved %q and %q, err = %v", p.ID, m.ID, err)
	}
	client := model.NewClient()
	probes := NewProbes(client, func() {})
	if err := probes.Check(t.Context(), configs, key, client.Bind); err != nil {
		t.Fatal(err)
	}
	probes.Wait()
	var state contracts.Snapshot
	probes.Project(&state, configs)
	checks := state.CustomProviders[1].ModelChecks
	if len(state.Models) != 1 || state.Models[0].ID != key || len(state.CustomProviders[0].ModelChecks) != 0 ||
		len(checks) != 1 || checks[0].State != "ready" || checks[0].ProviderID != "a" {
		t.Fatalf("models = %+v, checks = %+v, invalid provider checks = %+v", state.Models, checks, state.CustomProviders[0].ModelChecks)
	}
}

func TestModelCheckErrorRedaction(t *testing.T) {
	if strings.Contains(modelCheckError(errors.New("credential check-secret echoed by provider")), "check-secret") {
		t.Fatal("raw untrusted model error reached UI")
	}
	if modelCheckError(context.DeadlineExceeded) != "Model test timed out." {
		t.Fatal("timeout category lost")
	}
}

func TestModelFetchErrorRedaction(t *testing.T) {
	if strings.Contains(modelFetchError(errors.New("provider echoed fetch-secret")), "fetch-secret") {
		t.Fatal("raw untrusted provider error reached UI")
	}
	if modelFetchError(context.DeadlineExceeded) != "Model list request timed out." {
		t.Fatal("timeout category lost")
	}
}
