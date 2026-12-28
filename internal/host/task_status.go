package host

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func (e *Host) taskStatusTool(ownerID string) agent.Tool {
	def := model.Tool{
		Name:        "task_status",
		Description: "Inspect one owned shell task or child without waiting, consuming output or restarting it. Do not poll.",
		Parameters: map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"task_id"},
			"properties": map[string]any{
				"task_id": map[string]any{"type": "string", "minLength": 1, "description": "Background task ID or child_session_id."},
			},
		},
	}
	return sessionTool{definition: def, execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
		var input struct {
			TaskID string `json:"task_id"`
		}
		if err := json.Unmarshal(raw, &input); err != nil {
			return model.ToolOutput{}, err
		}
		if strings.TrimSpace(input.TaskID) == "" {
			return model.ToolOutput{}, errors.New("task_id is required")
		}
		e.mu.Lock()
		snapshot, err := e.taskStatusLocked(ctx, ownerID, input.TaskID)
		e.mu.Unlock()
		if err != nil {
			return model.ToolOutput{}, err
		}
		data, err := json.Marshal(snapshot)
		return model.ToolOutput{Text: string(data), Data: snapshot}, err
	}}
}

func (e *Host) taskStatusLocked(ctx context.Context, ownerID, taskID string) (contracts.TaskActivity, error) {
	var result contracts.TaskActivity
	if err := e.checkLocked(ctx); err != nil {
		return result, err
	}
	now := time.Now()
	var started, last, finished time.Time
	if session, ok := e.ownedSubagentLocked(ownerID, taskID); ok {
		result.Type, result.Status = "local_agent", session.LastOutcome
		started, finished = session.CreatedAt, session.UpdatedAt
		for i := len(e.state.Runs) - 1; i >= 0; i-- {
			record := e.state.Runs[i]
			if record.SessionID != taskID || record.Compacting {
				continue
			}
			started = record.StartedAt
			if record.FinishedAt != nil {
				finished = *record.FinishedAt
			}
			break
		}
		if run := e.runs[taskID]; run != nil && run.Subagent != nil {
			finished = time.Time{}
			last, result.LastReport, result.LastTool = run.Subagent.LastActivity, run.Subagent.LastReport, run.Subagent.LastTool
			result.Status = contracts.RunStatusRunning
			if session.Status == contracts.AwaitingInput {
				result.Status = "awaiting_input"
			}
			select {
			case <-run.Stopping():
				result.Status = contracts.RunStatusStopping
			default:
			}
			if current := run.Reply.Current(e.state.Messages[taskID]); current != nil {
				for _, b := range current.Blocks {
					if b.Tool != nil && b.Tool.Status == "running" {
						result.CurrentTool = b.Tool.Name
						break
					}
				}
			}
		}
	} else {
		owner := e.sessionTools[ownerID]
		if owner == nil || owner.tasks == nil {
			return result, errors.New("task not found in this conversation")
		}
		task, written, err := owner.tasks.Inspect(taskID)
		if err != nil {
			return result, err
		}
		result.Type, result.Status = "local_shell", task.Status
		started, last, finished = task.StartedAt, written, task.FinishedAt
		if task.Status == contracts.RunStatusRunning {
			result.CurrentTool = "shell"
		}
	}
	if last.IsZero() {
		last = started
	}
	if finished.IsZero() {
		finished = now
	} else {
		last = finished
	}
	result.TaskID = taskID
	result.ElapsedSeconds = max(0, int64(finished.Sub(started)/time.Second))
	result.LastActivitySecondsAgo = max(0, int64(now.Sub(last)/time.Second))
	return result, nil
}
