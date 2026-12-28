package legion

import (
	"errors"
	"fmt"
	"time"

	"gcode/internal/contracts"
)

func validateState(state contracts.LegionState) error {
	squads := make(map[string]bool)
	for _, squad := range state.Squads {
		if squad.ID == "" || squads[squad.ID] || squad.ProjectID == "" {
			return errors.New("invalid legion squad identity")
		}
		squads[squad.ID] = true
		if err := validateMembers(squad.Template, squad.Members); err != nil {
			return err
		}
	}
	projects := make(map[string]bool)
	operations := make(map[string]bool)
	jobs := make(map[string]bool)
	for i := range state.Operations {
		op := &state.Operations[i]
		if op.ID == "" || operations[op.ID] || len(op.Jobs) == 0 || op.Round < 1 || op.Task == "" {
			return errors.New("invalid legion operation")
		}
		operations[op.ID] = true
		if err := validateMembers(op.Template, op.Members); err != nil {
			return err
		}
		switch op.Stage {
		case contracts.LegionScouting, contracts.LegionPlanning, contracts.LegionFailed, contracts.LegionStopping, contracts.LegionStopped:
		case contracts.LegionAwaitingPlan, contracts.LegionImplementing, contracts.LegionReviewing,
			contracts.LegionChangesRequested, contracts.LegionFinalizing, contracts.LegionAwaitingAcceptance, contracts.LegionAccepted:
			if err := validateAssignments(op, op.Assignments); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unknown legion stage %q", op.Stage)
		}
		if op.Active() {
			squad := squadByID(&state, op.SquadID)
			if squad == nil || squad.ProjectID != op.ProjectID || projects[op.ProjectID] || squad.Template != op.Template {
				return errors.New("invalid active legion squad")
			}
			projects[op.ProjectID] = true
			for _, m := range op.Members {
				if current := memberByID(squad.Members, m.ID); current == nil || current.Role != m.Role {
					return errors.New("active legion member missing from squad")
				}
			}
		}
		for _, job := range op.Jobs {
			if job.ID == "" || jobs[job.ID] || memberByID(op.Members, job.MemberID) == nil {
				return errors.New("invalid legion job identity")
			}
			jobs[job.ID] = true
			switch job.Stage {
			case contracts.LegionScouting, contracts.LegionPlanning, contracts.LegionImplementing, contracts.LegionReviewing, contracts.LegionFinalizing:
			default:
				return fmt.Errorf("unknown legion job stage %q", job.Stage)
			}
			switch job.Status {
			case contracts.LegionJobDone, contracts.LegionJobFailed, contracts.LegionJobStopped:
			case contracts.LegionJobPending, contracts.LegionJobStarting, contracts.LegionJobRunning, contracts.LegionJobStopping:
				if !op.Active() {
					return errors.New("closed legion operation has unfinished jobs")
				}
			default:
				return fmt.Errorf("unknown legion job status %q", job.Status)
			}
		}
	}
	return nil
}

// An admitted session may already have changed files. Recovery never replays it.
func interrupt(state *contracts.LegionState, now time.Time) bool {
	changed := false
	for i := range state.Operations {
		op := &state.Operations[i]
		if !op.Active() {
			continue
		}
		stopping := op.Stage == contracts.LegionStopping
		for j := range op.Jobs {
			job := &op.Jobs[j]
			switch job.Status {
			case contracts.LegionJobPending, contracts.LegionJobStarting, contracts.LegionJobRunning, contracts.LegionJobStopping:
				changed = true
				job.FinishedAt, op.UpdatedAt = now, now
				if stopping {
					job.Status = contracts.LegionJobStopped
				} else {
					job.Status, job.Error = contracts.LegionJobFailed, "legion execution interrupted by host restart"
					op.Stage, op.Error = contracts.LegionFailed, job.Error
				}
			}
		}
		if stopping {
			closeOperation(squadByID(state, op.SquadID), op, contracts.LegionStopped, now)
			changed = true
		}
	}
	return changed
}
