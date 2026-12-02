package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gcode/internal/contracts"
)

const teamLeadFailure = "Lead execution failed: "

func (e *Engine) settleTeamLeadLocked(team *contracts.TeamRun, sessionID string, runErr error) {
	if team.SessionID == sessionID && team.Status == "active" && runErr != nil && !errors.Is(runErr, context.Canceled) {
		team.Reason = teamLeadFailure + runErr.Error()
		e.teamChangedLocked(team)
	}
}

func (e *Engine) wakeTeamLeadLocked(team *contracts.TeamRun) {
	if team.Status != "active" || e.runs[team.SessionID] != nil || strings.HasPrefix(team.Reason, teamLeadFailure) {
		return
	}
	if err := e.ensureSessionDataLocked(team.SessionID); err != nil {
		e.setTeamLeadReasonLocked(team, err.Error())
		return
	}
	recoverable := e.hasRecoverableTeamTurnLocked(team.SessionID)
	pending := len(e.pendingTeamMessageLocked(team.SessionID))
	if !recoverable && pending == 0 {
		return
	}
	// A crashed lead may have a persisted final checkpoint while a member's
	// result arrived afterward. Resume far enough to consume the mailbox;
	// ResumeFinal would otherwise return before Pending is called.
	if pending > 0 && recoverable {
		checkpoint := e.teamCheckpoints[team.SessionID]
		checkpoint.Final = false
		e.setTeamCheckpointLocked(team.SessionID, checkpoint)
	}
	if err := e.verifyTeamEffectsLocked(team.SessionID); err != nil {
		e.setTeamLeadReasonLocked(team, err.Error())
		return
	}
	if reason := e.teamSessionBlockLocked(team.SessionID); reason != "" {
		e.setTeamLeadReasonLocked(team, fmt.Sprintf("Lead tool needs review: %s", reason))
		return
	}
	leader := e.state.Sessions[e.sessionIndex(team.SessionID)]
	leader.ModelID, leader.ReasoningLevel = team.Selection.ModelID, team.Selection.Reasoning
	if err := e.startRunLocked(context.Background(), leader, "", nil); err != nil {
		e.setTeamLeadReasonLocked(team, err.Error())
	}
}

func (e *Engine) setTeamLeadReasonLocked(team *contracts.TeamRun, reason string) {
	if team.Reason == reason {
		return
	}
	previous := team.Reason
	team.Reason = reason
	e.teamChangedLocked(team)
	if err := e.persistLocked(team.SessionID); err != nil {
		team.Reason = previous
		return
	}
	e.publishLocked(contracts.Event{Kind: "team.changed", SessionID: team.SessionID})
}
