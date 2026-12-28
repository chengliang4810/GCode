package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gcode/internal/resources"
	sessions "gcode/internal/session"
	goals "gcode/internal/session/goal"
	"io"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

type sessionToolSet struct {
	tasks *agent.BackgroundTasks
	goals map[string]goals.Scope
}

func (e *Host) hasBackgroundTasksLocked(sessionID string) bool {
	owner := e.sessionTools[sessionID]
	if owner == nil {
		return false
	}
	if len(owner.goals) != 0 {
		return true
	}
	for _, task := range owner.tasks.List() {
		if task.Status == "running" {
			return true
		}
	}
	return false
}

func (e *Host) sessionRuntimeTools(session contracts.Session, loaded resources.Runtime) ([]agent.Tool, error) {
	shell := e.shellRuntime()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, errors.New("host is closed")
	}
	if e.state.SessionIndex(session.ID) < 0 {
		return nil, errors.New("session not found")
	}
	if e.sessionTools == nil {
		e.sessionTools = map[string]*sessionToolSet{}
	}
	if owner := e.sessionTools[session.ID]; owner != nil {
		return e.wrapSessionTools(session.ID, owner.tasks.Tools(loaded.EnvFile)), nil
	}
	owner := &sessionToolSet{goals: make(map[string]goals.Scope)}
	var tools []agent.Tool
	tools, owner.tasks = agent.NewToolSet(context.Background(), agent.RunToolOptions{
		Shell: shell, Env: loaded.Environment, EnvFile: loaded.EnvFile,
		OpenOutput: func(ctx context.Context) (io.WriteCloser, string, error) { return e.openToolOutput(ctx, session) },
		TaskStarted: func(taskID string) {
			e.mu.Lock()
			defer e.mu.Unlock()
			if e.closed || e.sessionTools[session.ID] != owner {
				return
			}
			if run := e.runs[session.ID]; run != nil {
				owner.goals[taskID] = run.Goal
			}
			e.publishLocked(contracts.Event{Kind: contracts.EventTaskChanged, SessionID: session.ID})
		},
		TaskCompleted: func(task contracts.BackgroundTask, report model.ToolOutput) {
			e.completeShellTask(session.ID, owner, task, report)
		},
	})
	e.sessionTools[session.ID] = owner
	return e.wrapSessionTools(session.ID, tools), nil
}

func (e *Host) wrapSessionTools(sessionID string, tools []agent.Tool) []agent.Tool {
	for i, inner := range tools {
		def := inner.Definition()
		if def.Name != "bash_output" && def.Name != "kill_shell" {
			continue
		}
		if def.Name == "bash_output" {
			tools[i] = sessionTool{definition: def, execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
				result, err := inner.Execute(ctx, "", raw)
				data, _ := result.Data.(map[string]any)
				if err != nil || data["retrieval_status"] != "success" {
					return result, err
				}
				task, _ := data["task"].(map[string]any)
				id, _ := task["task_id"].(string)
				if id == "" {
					return result, errors.New("missing shell task ID")
				}
				e.mu.Lock()
				if owner := e.sessionTools[sessionID]; owner != nil {
					delete(owner.goals, id)
				}
				e.consumeNotificationLocked(sessionID, "background-result-"+id)
				e.mu.Unlock()
				return result, err
			}}
			def.Name, def.Description = "task_output", "Retrieve a delegated subagent's result. Do not poll."
		} else {
			def.Name, def.Description = "task_stop", "Request cancellation of a delegated subagent."
		}
		tools = append(tools, e.sessionTaskTool(sessionID, def))
	}
	return append(tools, e.taskStatusTool(sessionID))
}

func (e *Host) sessionTaskTool(parentID string, def model.Tool) agent.Tool {
	return sessionTool{definition: def, execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
		var input struct {
			TaskID  string `json:"task_id"`
			Block   *bool  `json:"block"`
			Timeout *int   `json:"timeout"`
		}
		if err := json.Unmarshal(raw, &input); err != nil {
			return model.ToolOutput{}, err
		}
		e.mu.Lock()
		session, owned := e.ownedSubagentLocked(parentID, input.TaskID)
		if !owned {
			e.mu.Unlock()
			return model.ToolOutput{}, errors.New("subagent task is not owned by this conversation")
		}
		child := e.runs[input.TaskID]
		if def.Name == "task_stop" {
			status := session.LastOutcome
			if child != nil {
				child.Stop()
				status = "stopping"
			}
			e.mu.Unlock()
			return model.ToolOutput{Text: "Subagent task stop requested: " + input.TaskID, Data: map[string]any{
				"task_id": input.TaskID, "description": session.Title, "status": status,
			}}, nil
		}
		block, timeout := true, 30
		if input.Block != nil {
			block = *input.Block
		}
		if input.Timeout != nil {
			timeout = *input.Timeout
		}
		if timeout < 0 || timeout > 600 {
			e.mu.Unlock()
			return model.ToolOutput{}, errors.New("timeout must be 0..600 seconds")
		}
		e.mu.Unlock()
		if block && child != nil && timeout > 0 {
			timer := time.NewTimer(time.Duration(timeout) * time.Second)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return model.ToolOutput{}, ctx.Err()
			case <-child.Done():
			case <-timer.C:
			}
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		session, owned = e.ownedSubagentLocked(parentID, input.TaskID)
		if !owned {
			return model.ToolOutput{}, errors.New("subagent task is no longer available")
		}
		if err := e.journal.EnsureLoaded(input.TaskID); err != nil {
			return model.ToolOutput{}, err
		}
		defer e.evictIdleSessionsLocked()
		status := "running"
		if e.runs[input.TaskID] == nil {
			status = session.LastOutcome
			e.consumeNotificationLocked(parentID, "subagent-result-"+session.ID)
		}
		output := model.Message{Text: sessions.FinalReply(e.journal.Transcripts[session.ID].History)}
		var latest time.Time
		for _, run := range e.state.Runs {
			if run.SessionID == session.ID && !run.StartedAt.Before(latest) {
				latest, output.OutputFile = run.StartedAt, run.OutputFile
			}
		}
		output, err := agent.PrepareOutput(ctx, nil, output)
		if err != nil {
			return model.ToolOutput{}, err
		}
		text := fmt.Sprintf("task_id: %s\nstatus: %s\n%s", session.ID, status, output.Text)
		data := map[string]any{
			"task_id": session.ID, "description": session.Title, "status": status,
			"output": output.Text,
		}
		if output.OutputFile != "" {
			data["output_file"], data["output_truncated"] = output.OutputFile, true
		}
		return model.ToolOutput{Text: text, Data: data}, nil
	}}
}
