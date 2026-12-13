package engine

import (
	"testing"

	"gcode/internal/contracts"
)

func TestTeamMemberSelectionUsesOnlyTeamDefinition(t *testing.T) {
	for _, tc := range []struct {
		definition    contracts.TeamMemberDefinition
		model, effort string
	}{
		{contracts.TeamMemberDefinition{}, contracts.SubagentInheritModel, ""},
		{contracts.TeamMemberDefinition{Model: "team/review", Effort: "high"}, "team/review", "high"},
		{contracts.TeamMemberDefinition{Model: "invalid", Effort: "high"}, contracts.SubagentInheritModel, "high"},
	} {
		if got := teamMemberSelection(tc.definition); got.ModelID != tc.model || got.Reasoning != tc.effort {
			t.Errorf("teamMemberSelection(%+v) = %+v", tc.definition, got)
		}
	}
}
