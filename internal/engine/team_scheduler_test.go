package engine

import (
	"testing"

	"gcode/internal/contracts"
)

func TestTeamRunSettlementRequiresExplicitTaskCompletion(t *testing.T) {
	core := &Engine{state: contracts.Snapshot{
		Sessions: []contracts.Session{
			{ID: "lead"},
			{ID: "member-session", TeamID: "team", TeamMemberID: "member"},
		},
		TeamRuns: []contracts.TeamRun{{
			ID: "team", SessionID: "lead", Status: teamStatusActive,
			Members: []contracts.TeamMember{{ID: "member", SessionID: "member-session", Status: teamMemberRunning}},
			Tasks:   []contracts.TeamTask{{ID: "task", Title: "Review", OwnerID: "member", Status: teamTaskRunning}},
		}},
	}}

	core.teamRunSettledLocked(core.state.Sessions[1], &activeRun{output: "I found a possible issue."}, nil)
	team := core.state.TeamRuns[0]
	if team.Tasks[0].Status != teamTaskBlocked || team.Members[0].Status != teamMemberBlocked || len(team.Messages) != 1 {
		t.Fatalf("unconfirmed member result was accepted: %+v", team)
	}
	if team.Messages[0].To != "lead" || team.Messages[0].From != "member" {
		t.Fatalf("blocked result was not sent to the lead: %+v", team.Messages)
	}

	team.Tasks[0].Status, team.Tasks[0].Result = teamTaskCompleted, "verified change"
	team.Members[0].Status, team.Members[0].Reason = teamMemberRunning, ""
	core.teamRunSettledLocked(core.state.Sessions[1], &activeRun{output: "final reply"}, nil)
	if len(core.state.TeamRuns[0].Messages) != 2 || core.state.TeamRuns[0].Tasks[0].Status != teamTaskCompleted {
		t.Fatalf("explicit completion did not produce completion evidence: %+v", core.state.TeamRuns[0])
	}
}
