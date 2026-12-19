package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	sessions "gcode/internal/session"
	"io"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

type sessionToolSet struct {
	cleanup func()
	tasks   agent.BackgroundTasks
	goals   map[string]goalScope
}

func (e *Engine) hasBackgroundTasksLocked(sessionID string) bool {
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

func (e *Engine) sessionRuntimeTools(session contracts.Session, envFile string) ([]agent.Tool, error) {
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
	shell := e.state.Settings.General.Shell
	if run := e.runs[session.ID]; run != nil {
		shell = run.general.Shell
	}
	if owner := e.sessionTools[session.ID]; owner != nil {
		return e.wrapSessionTools(session.ID, owner.tasks.ToolsForShell(shell, envFile)), nil
	}
	environment, err := e.storage.ProcessEnvironment(session.StorageRootID, session.ID)
	if err != nil {
		return nil, err
	}
	owner := &sessionToolSet{goals: make(map[string]goalScope)}
	var tools []agent.Tool
	tools, owner.cleanup, owner.tasks = agent.RunToolSetWithTasks(context.Background(), agent.RunToolOptions{
		Shell: shell, Env: environment, EnvFile: envFile,
		OpenOutput: func() (io.WriteCloser, string, error) { return e.journal.OpenOutput(session) },
		TaskStarted: func(taskID string) {
			e.mu.Lock()
			defer e.mu.Unlock()
			if e.closed || e.sessionTools[session.ID] != owner {
				return
			}
			if run := e.runs[session.ID]; run != nil {
				owner.goals[taskID] = run.goal
			}
			e.publishLocked(contracts.Event{Kind: contracts.EventTaskChanged, SessionID: session.ID})
		},
		TaskCompleted: func(task contracts.BackgroundTask, preview string) {
			e.completeShellTask(session.ID, owner, task, preview)
		},
	})
	e.sessionTools[session.ID] = owner
	return e.wrapSessionTools(session.ID, tools), nil
}

func (e *Engine) wrapSessionTools(sessionID string, tools []agent.Tool) []agent.Tool {
	for i, inner := range tools {
		switch inner.Definition().Name {
		case "task_output", "task_stop":
			tools[i] = e.sessionTaskTool(sessionID, inner)
		}
	}
	return tools
}

func (e *Engine) sessionTaskTool(parentID string, inner agent.Tool) agent.Tool {
	return delegationTool{definition: inner.Definition(), execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
		var input struct {
			TaskID  string `json:"task_id"`
			Block   *bool  `json:"block"`
			Timeout *int   `json:"timeout"`
		}
		if err := json.Unmarshal(raw, &input); err != nil {
			return model.ToolOutput{}, err
		}
		e.mu.Lock()
		index := e.state.SessionIndex(input.TaskID)
		owned := index >= 0 && e.state.Sessions[index].ParentSessionID == parentID && e.state.Sessions[index].SubagentType != ""
		if !owned {
			e.mu.Unlock()
			result, err := inner.Execute(ctx, "", raw)
			if err == nil && inner.Definition().Name == "task_output" {
				if data, ok := result.Data.(map[string]any); ok && data["retrieval_status"] == "success" {
					e.mu.Lock()
					if owner := e.sessionTools[parentID]; owner != nil {
						delete(owner.goals, input.TaskID)
					}
					e.consumeNotificationLocked(parentID, "background-result-"+input.TaskID)
					e.mu.Unlock()
				}
			}
			return result, err
		}
		child := e.runs[input.TaskID]
		if inner.Definition().Name == "task_stop" {
			session := e.state.Sessions[index]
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
		index = e.state.SessionIndex(input.TaskID)
		if index < 0 {
			return model.ToolOutput{}, errors.New("subagent task is no longer available")
		}
		if err := e.journal.EnsureLoaded(input.TaskID); err != nil {
			return model.ToolOutput{}, err
		}
		defer e.evictIdleSessionsLocked()
		session := e.state.Sessions[index]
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
