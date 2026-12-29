package host

import (
	"context"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"gcode/internal/resources"
)

// Views observe availability without changing the last execution location.
// Run preparation owns rebinding; the client never probes host paths itself.
func (e *Host) refreshViewedWorkspace(ctx context.Context, id string) {
	e.mu.Lock()
	index := e.state.SessionIndex(id)
	if index < 0 {
		e.mu.Unlock()
		return
	}
	session := e.state.Sessions[index]
	var project contracts.Project
	for _, candidate := range e.state.Projects {
		if candidate.ID == session.ProjectID {
			project = candidate
			break
		}
	}
	e.mu.Unlock()
	if session.WorktreeID == "" || session.CWD == "" {
		return
	}
	missing, err := gitworkspace.WorkspaceRemoved(ctx, session, project)
	if err != nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	index = e.state.SessionIndex(id)
	if index >= 0 && gitworkspace.SameRecordedPath(e.state.Sessions[index].CWD, session.CWD) &&
		e.state.Sessions[index].WorktreeID == session.WorktreeID {
		e.state.Sessions[index].WorktreeMissing = missing
	}
}

func (e *Host) prepareSessionWorkspaceLocked(ctx context.Context, session contracts.Session, allowMove bool) (contracts.Session, error) {
	if session.ProjectID == "" && gitworkspace.SessionBinding(session).ID == "" {
		return session, nil
	}
	var project contracts.Project
	for _, candidate := range e.state.Projects {
		if candidate.ID == session.ProjectID {
			project = candidate
			break
		}
	}
	var next contracts.Session
	err := e.withStateUnlocked(false, func() error {
		var err error
		next, err = gitworkspace.PrepareWorkspace(ctx, session, project, allowMove)
		return err
	})
	return next, err
}

// Prompt substitutions must use the same destination as the upcoming task.
// Queued/steering inputs still belong to the running task until its boundary.
func (e *Host) sessionPromptDirectoryLocked(session contracts.Session, text string) (string, error) {
	if e.runs[session.ID] != nil || gitworkspace.SessionBinding(session).ID == "" || !resources.NeedsPromptExpansion(text) {
		return session.CWD, nil
	}
	next, err := e.prepareSessionWorkspaceLocked(context.Background(), session, !session.ManagedExecution())
	return next.CWD, err
}
