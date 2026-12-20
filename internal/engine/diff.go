package engine

import (
	sessions "gcode/internal/session"
	"gcode/internal/workspace"
	"path/filepath"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

type preparedToolChange struct {
	tool    *contracts.ToolCall
	id      string
	ended   bool
	run     *sessions.Execution
	before  *workspace.Before
	changes []contracts.Change
}

func (e *Engine) prepareToolChange(sessionID, runID string, event agent.Event) preparedToolChange {
	var call model.Call
	ended := false
	switch event := event.(type) {
	case agent.ToolStarted:
		call = event.Call
	case agent.ToolInputChanged:
		call = event.Call
	case agent.ToolEnded:
		call = event.Call
		ended = true
	default:
		return preparedToolChange{}
	}
	kind := contracts.ToolKindFor(call.Name)
	prepared := preparedToolChange{id: call.ID, ended: ended}
	if !ended {
		prepared.tool = sessions.NewToolCall(call, time.Now())
		if start, ok := event.(agent.ToolStarted); ok && kind == contracts.ToolMCP && start.DisplayName != "" {
			prepared.tool.Summary = start.DisplayName
		}
	}
	shell := kind == contracts.ToolExec
	edit := kind == contracts.ToolWriteFile || kind == contracts.ToolEditFile
	if !shell && !edit && (prepared.tool == nil || prepared.tool.Path == "") {
		return prepared
	}
	e.mu.Lock()
	run, index := e.runs[sessionID], e.state.SessionIndex(sessionID)
	if run == nil || run.ID != runID || index < 0 {
		e.mu.Unlock()
		return prepared
	}
	session := e.state.Sessions[index]
	before, exists := run.Edits[call.ID]
	e.mu.Unlock()
	prepared.run = run
	if tool := prepared.tool; tool != nil && tool.Path != "" && !filepath.IsAbs(tool.Path) {
		tool.Path = filepath.Join(session.CWD, tool.Path)
	}
	if ended {
		if exists {
			prepared.changes = before.Changes(session, call)
		}
		return prepared
	}
	if shell {
		if !exists {
			prepared.before = workspace.BeforeShell(session.CWD)
		}
	} else if edit && prepared.tool.Path != "" {
		prepared.before = workspace.BeforeEdit(prepared.tool.Path)
	}
	return prepared
}

func (e *Engine) refreshProjectFilesLocked(projectID string) {
	for _, project := range e.state.Projects {
		if project.ID == projectID {
			e.scheduleProjectFilesLocked(project)
			return
		}
	}
}
