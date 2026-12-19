package engine

import (
	"encoding/json"
	"gcode/internal/workspace"
	"path/filepath"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func tracksWorkingTree(kind contracts.ToolKind) bool {
	return kind == contracts.ToolExec
}

func carriesToolDiff(kind contracts.ToolKind) bool {
	return kind == contracts.ToolWriteFile || kind == contracts.ToolEditFile
}

func (e *Engine) toolPathLocked(sessionID string, call model.Call) string {
	var args struct {
		Path string `json:"path"`
	}
	if json.Unmarshal([]byte(call.Arguments), &args) != nil {
		return ""
	}
	path := args.Path
	if i := e.state.SessionIndex(sessionID); i >= 0 && path != "" && !filepath.IsAbs(path) {
		path = filepath.Join(e.state.Sessions[i].CWD, path)
	}
	return path
}

type preparedToolChange struct {
	id      string
	ended   bool
	run     *activeRun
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
	if !tracksWorkingTree(kind) && !carriesToolDiff(kind) {
		return preparedToolChange{}
	}
	e.mu.Lock()
	run := e.runs[sessionID]
	index := e.state.SessionIndex(sessionID)
	if run == nil || run.id != runID || index < 0 {
		e.mu.Unlock()
		return preparedToolChange{}
	}
	session := e.state.Sessions[index]
	before, exists := run.edits[call.ID]
	path := e.toolPathLocked(sessionID, call)
	e.mu.Unlock()
	prepared := preparedToolChange{run: run, id: call.ID, ended: ended}
	if ended {
		if exists {
			prepared.changes = before.Changes(session, call)
		}
		return prepared
	}
	if tracksWorkingTree(kind) {
		if !exists {
			prepared.before = workspace.BeforeShell(session.CWD)
		}
	} else if path != "" {
		prepared.before = workspace.BeforeEdit(path)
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
