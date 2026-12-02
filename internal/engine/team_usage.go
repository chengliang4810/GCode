package engine

import (
	"slices"
	"strings"

	"gcode/internal/contracts"
)

// A team uses only the owning run's accounting. The parent conversation's
// aggregate includes descendants, so merging it would count members twice.
func (e *Engine) projectTeamUsageLocked(snapshot *contracts.Snapshot) {
	if len(snapshot.TeamRuns) == 0 {
		return
	}
	snapshot.TeamRuns = slices.Clone(snapshot.TeamRuns)
	teams := make(map[string]*contracts.TeamRun, len(snapshot.TeamRuns))
	for i := range snapshot.TeamRuns {
		team := &snapshot.TeamRuns[i]
		team.Members = slices.Clone(team.Members)
		team.Usage, team.LeadUsage = contracts.ModelRequestTotals{}, contracts.ModelRequestTotals{}
		for i := range team.Members {
			team.Members[i].Usage = contracts.ModelRequestTotals{}
		}
		teams[team.ID] = team
	}
	seen := make(map[string]bool)
	for _, run := range e.state.Runs {
		team := teams[run.TeamID]
		if team == nil || seen[run.ID] {
			continue
		}
		seen[run.ID] = true
		usage := e.state.Metrics[run.SessionID].OwnTurns[run.ID].Totals
		if run.SessionID == team.SessionID {
			team.LeadUsage.Merge(usage)
		} else {
			for i := range team.Members {
				if team.Members[i].SessionID == run.SessionID {
					team.Members[i].Usage.Merge(usage)
					break
				}
			}
		}
		team.Usage.Merge(usage)
	}
}

func (e *Engine) attachLeadRunToTeamLocked(team contracts.TeamRun) {
	run := e.runs[team.SessionID]
	if run == nil {
		return
	}
	for i := len(e.state.Runs) - 1; i >= 0; i-- {
		record := &e.state.Runs[i]
		if record.ID == run.id && strings.TrimSpace(record.TeamID) == "" {
			record.TeamID = team.ID
			e.markSessionDirtyLocked(team.SessionID)
			return
		}
	}
}
