package engine

import (
	"testing"

	"gcode/internal/contracts"
)

func TestTeamMemberSelectionPriorityAndExplicitInherit(t *testing.T) {
	settings := contracts.SubagentProfile{
		ID: "review", Model: &contracts.ModelSelection{ModelID: "provider/model", Reasoning: "high"},
		Source: contracts.SubagentProfileSourceSettings, ModelSource: contracts.SubagentModelSourceSettings,
	}
	selection, err := teamMemberSelection(settings, contracts.TeamMemberDefinition{Model: "other-route", Effort: "max"})
	if err != nil || selection.ModelID != "provider/model" || selection.Reasoning != "high" {
		t.Fatalf("settings selection was overridden: %+v, %v", selection, err)
	}

	file := contracts.SubagentProfile{
		ID: "review", Model: &contracts.ModelSelection{ModelID: "file-route", Reasoning: "low"},
		Source: contracts.SubagentProfileSourceProject, ModelSource: contracts.SubagentModelSourceFile,
	}
	selection, err = teamMemberSelection(file, contracts.TeamMemberDefinition{Model: "team-route", Effort: "max"})
	if err != nil || selection.ModelID != "team-route" || selection.Reasoning != "max" {
		t.Fatalf("template selection did not override file default: %+v, %v", selection, err)
	}

	selection, err = teamMemberSelection(contracts.SubagentProfile{ID: "review"}, contracts.TeamMemberDefinition{})
	if err != nil || selection.ModelID != contracts.SubagentInheritModel {
		t.Fatalf("implicit model was not explicit inherit: %+v, %v", selection, err)
	}
	selection, err = teamMemberSelection(file, contracts.TeamMemberDefinition{Model: "provider/model", Effort: "high"})
	if err != nil || selection.ModelID != "file-route" || selection.Reasoning != "high" {
		t.Fatalf("invalid template model did not retain file route and valid effort: %+v, %v", selection, err)
	}
	selection, err = teamMemberSelection(contracts.SubagentProfile{
		ID: "settings-without-model", Source: contracts.SubagentProfileSourceSettings,
	}, contracts.TeamMemberDefinition{Model: "team-route", Effort: "max"})
	if err != nil || selection.ModelID != "team-route" || selection.Reasoning != "max" {
		t.Fatalf("an omitted Settings model incorrectly suppressed the template default: %+v, %v", selection, err)
	}
}

func TestTeamMemberSettingsExplicitInheritSuppressesTemplate(t *testing.T) {
	selection, err := teamMemberSelection(contracts.SubagentProfile{
		ID: "review", Source: contracts.SubagentProfileSourceSettings,
		ModelSource: contracts.SubagentModelSourceSettings, ModelSet: true,
	}, contracts.TeamMemberDefinition{Model: "team-route", Effort: "high"})
	if err != nil || selection.ModelID != contracts.SubagentInheritModel || selection.Reasoning != "" {
		t.Fatalf("explicit Settings inherit fell through to template: %+v, %v", selection, err)
	}
	selection, err = teamMemberSelection(contracts.SubagentProfile{ID: "review", ModelSet: true}, contracts.TeamMemberDefinition{Model: "team-route"})
	if err != nil || selection.ModelID != contracts.SubagentInheritModel {
		t.Fatalf("the explicit inherit marker was ignored without a source tag: %+v, %v", selection, err)
	}
}

func TestCanonicalTeamModelKeyUsesStableCanonicalRouteNamesOnly(t *testing.T) {
	e := &Engine{state: contracts.Snapshot{VirtualRoutes: []contracts.VirtualRoute{{
		ID: "daily", Name: "Daily coding", Alias: "quick",
	}}}}
	if got := e.canonicalTeamModelKeyLocked("daily coding"); got != "virtual:daily" {
		t.Fatalf("canonical route name was not stabilized: %q", got)
	}
	if got := e.canonicalTeamModelKeyLocked("quick"); got != "quick" {
		t.Fatalf("route alias was incorrectly stabilized: %q", got)
	}
	if got := e.canonicalTeamModelKeyLocked("missing"); got != "missing" {
		t.Fatalf("missing route name was not retained: %q", got)
	}
}
