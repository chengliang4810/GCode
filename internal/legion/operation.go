package legion

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
)

func deploy(state *contracts.LegionState, squad *contracts.LegionSquad, task string, now time.Time) {
	op := contracts.LegionOperation{
		ID: contracts.NewID("operation"), ProjectID: squad.ProjectID, SquadID: squad.ID,
		SquadName: squad.Name, Template: squad.Template, Members: slices.Clone(squad.Members),
		Orders: squad.Orders, Objectives: squad.Objectives, Task: task,
		Round: 1, CreatedAt: now, UpdatedAt: now,
	}
	queueRole(&op, contracts.LegionScouting, contracts.LegionScout, now)
	if len(op.Jobs) == 0 {
		queueRole(&op, contracts.LegionPlanning, contracts.LegionCommander, now)
	}
	state.Operations = append(state.Operations, op)
	squad.Stats.Operations++
	squad.UpdatedAt = now
}

func queueRole(op *contracts.LegionOperation, stage contracts.LegionStage, role contracts.LegionRole, now time.Time) {
	for _, member := range op.Members {
		if member.Role == role {
			queue(op, stage, contracts.LegionAssignment{MemberID: member.ID, Task: op.Task}, now)
		}
	}
}

func queue(op *contracts.LegionOperation, stage contracts.LegionStage, a contracts.LegionAssignment, now time.Time) {
	job := contracts.LegionJob{
		ID: contracts.NewID("job"), MemberID: a.MemberID, Round: op.Round,
		Stage: stage, Status: contracts.LegionJobPending, Task: a.Task, Paths: slices.Clone(a.Paths),
		Feedback: op.Feedback, CreatedAt: now,
	}
	if op.Template == contracts.LegionAssault && stage == contracts.LegionImplementing {
		if prior := lastJob(op, stage, a.MemberID); prior != nil && prior.WorktreePath != "" {
			job.WorktreePath, job.Branch = prior.WorktreePath, prior.Branch
		} else {
			job.Branch = "legion-" + job.ID
		}
	}
	op.Stage = stage
	op.Jobs = append(op.Jobs, job)
}

func lastJob(op *contracts.LegionOperation, stage contracts.LegionStage, memberID string) *contracts.LegionJob {
	for i := len(op.Jobs) - 1; i >= 0; i-- {
		job := &op.Jobs[i]
		if job.Stage == stage && job.MemberID == memberID {
			return job
		}
	}
	return nil
}

func editOperation(state *contracts.LegionState, op *contracts.LegionOperation, cmd contracts.EditLegion, now time.Time) error {
	squad := squadByID(state, op.SquadID)
	switch cmd.Action {
	case contracts.LegionConfirm:
		if op.Stage == contracts.LegionAwaitingPlan {
			for _, a := range op.Assignments {
				queue(op, contracts.LegionImplementing, a, now)
			}
			return nil
		}
	case contracts.LegionRework:
		switch op.Stage {
		case contracts.LegionAwaitingPlan:
			if cmd.MemberID != "" {
				return errors.New("plan feedback goes to the commander")
			}
			op.Feedback = strings.TrimSpace(cmd.Feedback)
			queueRole(op, contracts.LegionPlanning, contracts.LegionCommander, now)
			return nil
		case contracts.LegionChangesRequested, contracts.LegionAwaitingAcceptance:
			return rework(squad, op, cmd, now)
		}
	case contracts.LegionAccept:
		if op.Stage == contracts.LegionAwaitingAcceptance {
			closeOperation(squad, op, contracts.LegionAccepted, now)
			return nil
		}
	case contracts.LegionRetry:
		if op.Stage == contracts.LegionFailed {
			return retry(op, now)
		}
	case contracts.LegionStop:
		stop(squad, op, now)
		return nil
	}
	return fmt.Errorf("cannot %s during legion stage %s", cmd.Action, op.Stage)
}

func rework(squad *contracts.LegionSquad, op *contracts.LegionOperation, cmd contracts.EditLegion, now time.Time) error {
	op.Feedback = strings.TrimSpace(cmd.Feedback)
	op.Round++
	op.Summary, op.WinnerID = "", ""
	for _, a := range op.Assignments {
		if cmd.MemberID != "" && cmd.MemberID != a.MemberID {
			continue
		}
		queue(op, contracts.LegionImplementing, a, now)
		memberByID(squad.Members, a.MemberID).Stats.Reworks++
	}
	if op.Stage != contracts.LegionImplementing {
		return errors.New("rework target must be an assigned engineer")
	}
	squad.Stats.Reworks++
	squad.UpdatedAt = now
	return nil
}

func retry(op *contracts.LegionOperation, now time.Time) error {
	for _, job := range op.Jobs {
		if job.Status == contracts.LegionJobStarting || job.Status == contracts.LegionJobRunning {
			return errors.New("wait for active legion jobs before retrying")
		}
	}
	stage := op.Jobs[len(op.Jobs)-1].Stage
	for _, member := range op.Members {
		prior := lastJob(op, stage, member.ID)
		if prior == nil || prior.Round != op.Round || prior.Status != contracts.LegionJobFailed {
			continue
		}
		queue(op, stage, contracts.LegionAssignment{
			MemberID: prior.MemberID, Task: prior.Task, Paths: prior.Paths,
		}, now)
	}
	if op.Stage == contracts.LegionFailed {
		return errors.New("no failed legion jobs to retry")
	}
	op.Error = ""
	return nil
}

func stop(squad *contracts.LegionSquad, op *contracts.LegionOperation, now time.Time) {
	op.Stage = contracts.LegionStopping
	waiting := false
	for i := range op.Jobs {
		job := &op.Jobs[i]
		switch job.Status {
		case contracts.LegionJobPending, contracts.LegionJobStarting:
			job.Status, job.FinishedAt = contracts.LegionJobStopped, now
		case contracts.LegionJobRunning, contracts.LegionJobStopping:
			job.Status = contracts.LegionJobStopping
			waiting = true
		}
	}
	if !waiting {
		closeOperation(squad, op, contracts.LegionStopped, now)
	}
}

func closeOperation(squad *contracts.LegionSquad, op *contracts.LegionOperation, stage contracts.LegionStage, now time.Time) {
	op.Stage, op.FinishedAt = stage, now
	squad.UpdatedAt = now
	won := stage == contracts.LegionAccepted
	if won {
		squad.Stats.Wins++
	} else {
		squad.Stats.Stopped++
	}
	for i := range squad.Members {
		m := &squad.Members[i]
		if !slices.ContainsFunc(op.Jobs, func(j contracts.LegionJob) bool {
			return j.MemberID == m.ID && j.SessionID != ""
		}) {
			continue
		}
		m.Stats.Operations++
		if !won {
			m.Stats.Stopped++
		} else if op.Template != contracts.LegionAssault || m.Role != contracts.LegionEngineer || m.ID == op.WinnerID {
			m.Stats.Wins++
		}
	}
	op.Members = slices.Clone(squad.Members)
}

// Advance only after every parallel job in this stage is complete.
func advance(op *contracts.LegionOperation, job *contracts.LegionJob, now time.Time) error {
	if op.Stage == contracts.LegionFailed {
		return nil
	}
	for _, j := range op.Jobs {
		switch j.Status {
		case contracts.LegionJobPending, contracts.LegionJobStarting, contracts.LegionJobRunning:
			return nil
		}
	}
	switch job.Stage {
	case contracts.LegionScouting:
		queueRole(op, contracts.LegionPlanning, contracts.LegionCommander, now)
	case contracts.LegionPlanning:
		result, err := parsePlan(op, job.Output)
		if err != nil {
			return err
		}
		op.Plan, op.Assignments = result.Plan, result.Assignments
		op.Stage = contracts.LegionAwaitingPlan
	case contracts.LegionImplementing:
		queueRole(op, contracts.LegionReviewing, contracts.LegionReviewer, now)
	case contracts.LegionReviewing:
		result, err := parseReview(op, job.Output)
		if err != nil {
			return err
		}
		op.Review, op.WinnerID = result.Review, result.WinnerID
		if !*result.Approved {
			op.Stage = contracts.LegionChangesRequested
			return nil
		}
		queueRole(op, contracts.LegionFinalizing, contracts.LegionCommander, now)
	case contracts.LegionFinalizing:
		op.Summary = job.Output
		op.Stage = contracts.LegionAwaitingAcceptance
	}
	return nil
}
