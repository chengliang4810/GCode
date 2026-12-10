package engine

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
)

func (e *Engine) stopGoalWorkLocked(scope goalScope, tasks map[string]goalEffect) {
	for _, run := range e.runs {
		if run.goal == scope {
			run.goalCanceled = true
			run.cancel()
		}
	}
	for taskID, effect := range tasks {
		if owner := e.sessionTools[effect.SessionID]; owner != nil {
			_ = owner.tasks.Stop(taskID)
		}
	}
}

func (e *Engine) goalLiveTasksLocked(scope goalScope) map[string]string {
	result := map[string]string{}
	for taskID, effect := range e.goalCheckpointLocked(scope).Tasks {
		if e.goalTaskStatusLocked(effect.SessionID, taskID) == "running" {
			result[effect.TodoID] = "Waiting for background task " + taskID
		}
	}
	return result
}

func (e *Engine) goalTaskStillRunningLocked(scope goalScope, taskID string) bool {
	if effect, ok := e.goalCheckpointLocked(scope).Tasks[taskID]; ok {
		return e.goalTaskStatusLocked(effect.SessionID, taskID) == "running"
	}
	return false
}

func (e *Engine) goalTaskStatusLocked(ownerID, taskID string) string {
	if owner := e.sessionTools[ownerID]; owner != nil {
		for _, task := range owner.tasks.List() {
			if task.ID == taskID {
				return task.Status
			}
		}
	}
	if index := e.sessionIndex(taskID); index >= 0 {
		s := e.state.Sessions[index]
		if s.ParentSessionID == ownerID && s.SubagentType != "" {
			if e.runs[taskID] != nil {
				return "running"
			}
			if s.LastOutcome == "completed" || s.LastOutcome == "failed" || s.LastOutcome == "interrupted" {
				return s.LastOutcome
			}
		}
	}
	return ""
}

// Dispatching a task does not prove its outcome. If its handle was lost on
// restart, the host must get confirmation before retrying that operation.
func (e *Engine) refreshGoalTasksLocked(scope goalScope) bool {
	goal := e.goalLocked(scope)
	if goal == nil {
		return false
	}
	checkpoint := e.goalCheckpointLocked(scope)
	if len(checkpoint.Tasks) == 0 {
		return false
	}
	checkpoint.Tasks = maps.Clone(checkpoint.Tasks)
	changed := false
	for _, taskID := range slices.Sorted(maps.Keys(checkpoint.Tasks)) {
		effect := checkpoint.Tasks[taskID]
		status := e.goalTaskStatusLocked(effect.SessionID, taskID)
		if status == "running" {
			continue
		}
		delete(checkpoint.Tasks, taskID)
		changed = true
		if status == "" {
			effect.Uncertain = true
			key := effect.RunID + "/" + effect.CallID
			checkpoint.Effects = maps.Clone(checkpoint.Effects)
			if checkpoint.Effects == nil {
				checkpoint.Effects = make(map[string]goalEffect)
			}
			checkpoint.Effects[key] = effect
			e.askGoalEffectQuestionLocked(scope.sessionID, goal, &checkpoint, key, effect)
			continue
		}
		note := fmt.Sprintf("Background task %s (item %s) ended as %s. Inspect its saved result before repeating any work.", taskID, effect.TodoID, status)
		if status == "completed" {
			now := time.Now()
			goal.LastProgressAt, goal.LastProgress = &now, note
			checkpoint.Progress.Rounds, checkpoint.Progress.Untried = 0, nil
		}
		checkpoint.TaskResults = append(slices.Clone(checkpoint.TaskResults), note)
		checkpoint.TaskResults = checkpoint.TaskResults[max(0, len(checkpoint.TaskResults)-32):]
	}
	if changed {
		checkpoint.TaskVersion++
		if goal.Status == contracts.GoalActive && goal.Phase == contracts.GoalWaiting && goal.Wait != nil {
			switch goal.Wait.Kind {
			case contracts.GoalWaitTask, contracts.GoalWaitProgress, contracts.GoalWaitInput, contracts.GoalWaitExternal:
				goal.Phase, goal.Wait, goal.Reason = contracts.GoalQueued, nil, ""
				goal.UpdatedAt = time.Now()
			}
		}
		e.setGoalCheckpointLocked(scope.sessionID, checkpoint)
		e.markSessionDirtyLocked(scope.sessionID)
	}
	return changed
}

func (e *Engine) goalTaskContextLocked(scope goalScope) string {
	notes := e.goalCheckpointLocked(scope).TaskResults
	if len(notes) == 0 {
		return ""
	}
	return "\n\nObserved background task outcomes:\n" + strings.Join(notes, "\n")
}

func (e *Engine) appendGoalTaskResultLocked(scope goalScope, checkpoint goalCheckpoint, note string) {
	checkpoint.TaskResults = append(slices.Clone(checkpoint.TaskResults), goalExcerpt(note, 2048))
	checkpoint.TaskResults = checkpoint.TaskResults[max(0, len(checkpoint.TaskResults)-32):]
	checkpoint.TaskVersion++
	e.setGoalCheckpointLocked(scope.sessionID, checkpoint)
}
