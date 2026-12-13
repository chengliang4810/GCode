package engine

import (
	"errors"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestDeletingConfiguredModelsResetsOnlyDirectSubagentSelections(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	provider := model.Provider{
		ID: "cleanup", Name: "Cleanup", Protocol: model.Chat, BaseURL: "http://127.0.0.1",
		Models: []model.Model{{ID: "gone"}, {ID: "kept"}},
	}
	save := func(value model.Provider) {
		t.Helper()
		if err := core.Execute(t.Context(), contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: value}}); err != nil {
			t.Fatal(err)
		}
	}
	save(provider)
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.Subagents = append(state.Settings.Subagents, contracts.SubagentProfile{
		ID: "direct", Name: "Direct", Description: "Direct selection",
		Model: &contracts.ModelSelection{ModelID: "cleanup/gone", Reasoning: "high"},
	})
	state.Settings.Subagents = append(state.Settings.Subagents, contracts.SubagentProfile{
		ID: "route", Name: "Route", Description: "Route selection",
		Model: &contracts.ModelSelection{ModelID: "other/review", Reasoning: "high"},
	})
	state.Settings.Subagents = append(state.Settings.Subagents, contracts.SubagentProfile{
		ID: "provider", Name: "Provider", Description: "Provider selection",
		Model: &contracts.ModelSelection{ModelID: "cleanup/kept", Reasoning: "low"},
	})
	if err := core.Execute(t.Context(), contracts.Command{Kind: "settings.update", Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	draft := currentSettings(t, core)
	save(model.Provider{
		ID: provider.ID, Name: provider.Name, Protocol: provider.Protocol, BaseURL: provider.BaseURL,
		Models: []model.Model{{ID: "kept"}},
	})
	if err := core.Execute(t.Context(), contracts.Command{Kind: "settings.update", Settings: &draft}); !errors.Is(err, contracts.ErrSettingsChanged) {
		t.Fatalf("saving a draft that references the deleted model: %v", err)
	}
	state, err = core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var direct, route contracts.SubagentProfile
	for _, profile := range state.Settings.Subagents {
		if profile.ID == "direct" {
			direct = profile
		}
		if profile.ID == "route" {
			route = profile
		}
	}
	if direct.Model != nil || !direct.ModelSet || direct.ModelSource != contracts.SubagentModelSourceSettings {
		t.Fatalf("deleted direct model was not reset to explicit inherit: %+v", direct)
	}
	if route.Model == nil || route.Model.ModelID != "other/review" {
		t.Fatalf("other provider selection was reset with provider model: %+v", route)
	}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "provider.delete", ID: provider.ID}); err != nil {
		t.Fatal(err)
	}
	state, err = core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range state.Settings.Subagents {
		if profile.ID == "provider" && (profile.Model != nil || !profile.ModelSet || profile.ModelSource != contracts.SubagentModelSourceSettings) {
			t.Fatalf("provider deletion did not reset the direct model: %+v", profile)
		}
		if profile.ID == "route" && (profile.Model == nil || profile.Model.ModelID != "other/review") {
			t.Fatalf("provider deletion changed a other provider selection: %+v", profile)
		}
	}
}
