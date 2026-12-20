package goal

import (
	"errors"
	"strings"
	"time"

	"gcode/internal/contracts"
)

type Action uint8

const (
	None Action = iota
	Start
	Save
	Stop
	Resume
)

func Apply(session *contracts.Session, command contracts.UpdateGoal, running bool, activeID string, now time.Time) (Action, error) {
	if err := command.Validate(); err != nil {
		return None, err
	}
	if session.ManagedExecution() {
		return None, errors.New("subagent sessions cannot own goals")
	}
	if (session.Archived || session.PlanMode) && (command.Action == contracts.GoalSet || command.Action == contracts.GoalReplace || command.Action == contracts.GoalResume) {
		return None, errors.New("restore the conversation and exit plan mode before running a goal")
	}
	if command.Action == contracts.GoalSet || command.Action == contracts.GoalReplace {
		if command.Action == contracts.GoalSet && session.Goal != nil && session.Goal.Status != contracts.GoalComplete {
			return None, errors.New("a goal already exists; use /goal replace <objective> to replace it")
		}
		if running || session.RunningSubagents > 0 {
			return None, errors.New("pause the current goal and wait for its tasks to stop before replacing it")
		}

		session.Goal = New(contracts.NewID("goal"), *command.Goal, now)
		return Start, nil
	}
	goal := session.Goal
	if goal == nil || goal.ID != command.ID {
		return None, errors.New("the goal changed; refresh before applying this action")
	}
	switch command.Action {
	case contracts.GoalEdit:
		return edit(session, *command.GoalEdit, running, now)
	case contracts.GoalPause:
		if goal.Status == contracts.GoalComplete || goal.Status == contracts.GoalBudgetLimited {
			return None, nil
		}
		SetStatus(goal, contracts.GoalPaused, "Paused by the user.", now)
		return Stop, nil
	case contracts.GoalClear:
		session.Goal = nil
		return Stop, nil
	case contracts.GoalResume:
		if goal.Status == contracts.GoalComplete {
			return None, errors.New("the goal is already complete")
		}
		if Spent(goal) {
			return None, errors.New("increase or remove the token budget before resuming")
		}
		if running {
			if goal.Running() && goal.ID == activeID {
				return None, nil
			}
			return None, errors.New("wait for the current run to finish before resuming the goal")
		}
		SetStatus(goal, contracts.GoalActive, "", now)
		return Resume, nil
	}
	return None, errors.New("unknown goal action")
}

func edit(session *contracts.Session, change contracts.GoalEditInput, running bool, now time.Time) (Action, error) {
	goal := session.Goal
	if goal.Revision != change.ExpectedRevision {
		return None, errors.New("the goal changed; reload before saving")
	}
	goal = goal.Clone()
	goal.Objective = strings.TrimSpace(change.Objective)
	goal.TokenBudget = nil
	if change.TokenBudget != nil {
		goal.TokenBudget = new(*change.TokenBudget)
	}
	goal.Revision++
	goal.UpdatedAt = now
	action := Save
	switch goal.Status {
	case contracts.GoalActive, contracts.GoalComplete, contracts.GoalBudgetLimited:
		if Spent(goal) {
			SetStatus(goal, contracts.GoalBudgetLimited, "Token budget reached.", now)
		} else if goal.ResumesOnEdit(goal.TokenBudget) {
			if session.Archived || session.PlanMode || running {
				return None, errors.New("restore the conversation and finish the current turn before restarting the goal")
			}
			SetStatus(goal, contracts.GoalActive, "", now)
			action = Resume
		}
	}
	session.Goal = goal
	return action, nil
}
