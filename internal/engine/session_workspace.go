package engine

import (
	"context"
	"errors"
	"fmt"
	"os"

	"gcode/internal/contracts"
)

func linkedSessionWorkspace(session contracts.Session, project contracts.Project) bool {
	return session.WorktreeID != "" && project.ID != "" && session.CWD != "" &&
		!sameRecordedPath(session.CWD, project.Path)
}

// Views observe availability without changing the last execution location.
// Run preparation owns rebinding; the client never probes host paths itself.
func (e *Engine) refreshViewedWorkspace(id string) {
	e.mu.Lock()
	index := e.sessionIndex(id)
	if index < 0 {
		e.mu.Unlock()
		return
	}
	session := e.state.Sessions[index]
	e.mu.Unlock()
	if session.WorktreeID == "" || session.CWD == "" {
		return
	}
	_, err := os.Stat(session.CWD)
	missing := errors.Is(err, os.ErrNotExist)
	e.mu.Lock()
	defer e.mu.Unlock()
	index = e.sessionIndex(id)
	if index >= 0 && sameRecordedPath(e.state.Sessions[index].CWD, session.CWD) &&
		e.state.Sessions[index].WorktreeID == session.WorktreeID {
		e.state.Sessions[index].WorktreeMissing = missing
	}
}

// Prepare outside the state view lock before loading instructions, hooks or tools.
// A missing linked checkout may move only at a new task boundary. Other failures
// and replaced directories must never silently choose a different workspace.
func prepareSessionWorkspace(ctx context.Context, session contracts.Session, project contracts.Project,
	allowMove bool,
) (contracts.Session, error) {
	if !linkedSessionWorkspace(session, project) {
		return session, nil
	}
	info, err := os.Stat(session.CWD)
	if err == nil {
		if !info.IsDir() {
			return session, errors.New("session worktree path is no longer a directory")
		}
		probe, cancel := context.WithTimeout(ctx, runSourceTimeout)
		defer cancel()
		repo, err := inspectRunSource(probe, session.CWD)
		if err != nil {
			return session, fmt.Errorf("verify session worktree: %w", err)
		}
		if !sameCheckoutPath(repo.root, session.CWD) {
			return session, errors.New("session worktree was replaced by a different directory")
		}
		common, err := gitOutput(probe, session.CWD, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return session, err
		}
		projectCommon, err := gitOutput(probe, project.Path, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return session, err
		}
		if !sameCheckoutPath(common, projectCommon) {
			return session, errors.New("session worktree now belongs to a different repository")
		}
		return session, nil
	}
	if !errors.Is(err, os.ErrNotExist) || !allowMove {
		return session, fmt.Errorf("session worktree: %w", err)
	}
	probe, cancel := context.WithTimeout(ctx, runSourceTimeout)
	defer cancel()
	repo, err := inspectRunSource(probe, project.Path)
	if err != nil {
		return session, fmt.Errorf("project workspace unavailable: %w", err)
	}
	next := session
	next.CWD, next.Branch, next.WorktreeID = project.Path, repo.branch, ""
	next.WorktreeMissing = false
	next.SourceContext = sourceContext(repo, next.CWD, next.WorktreeID)
	return next, nil
}

func (e *Engine) prepareSessionWorkspaceLocked(ctx context.Context, session contracts.Session, allowMove bool) (contracts.Session, error) {
	var project contracts.Project
	for _, candidate := range e.state.Projects {
		if candidate.ID == session.ProjectID {
			project = candidate
			break
		}
	}
	if !linkedSessionWorkspace(session, project) {
		return session, nil
	}
	var next contracts.Session
	err := e.withStateUnlocked(false, func() error {
		var err error
		next, err = prepareSessionWorkspace(ctx, session, project, allowMove)
		return err
	})
	return next, err
}

// Prompt substitutions must use the same destination as the upcoming task.
// Queued/steering inputs still belong to the running task until its boundary.
func (e *Engine) sessionPromptDirectoryLocked(session contracts.Session) (string, error) {
	if e.runs[session.ID] != nil || session.WorktreeID == "" {
		return session.CWD, nil
	}
	next, err := e.prepareSessionWorkspaceLocked(context.Background(), session, session.SubagentType == "")
	return next.CWD, err
}
