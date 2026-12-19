package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gcode/internal/contracts"
)

func linkedSessionWorkspace(session contracts.Session, project contracts.Project) bool {
	return session.WorktreeID != "" && project.ID != "" && session.CWD != "" &&
		!sameRecordedPath(session.CWD, project.Path)
}

// Views observe availability without changing the last execution location.
// Run preparation owns rebinding; the client never probes host paths itself.
func (e *Engine) refreshViewedWorkspace(ctx context.Context, id string) {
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
	missing, err := sessionWorkspaceRemoved(ctx, session, project)
	if err != nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	index = e.state.SessionIndex(id)
	if index >= 0 && sameRecordedPath(e.state.Sessions[index].CWD, session.CWD) &&
		e.state.Sessions[index].WorktreeID == session.WorktreeID {
		e.state.Sessions[index].WorktreeMissing = missing
	}
}

// A leftover folder is not a checkout. Treat it as removed only when Git
// confirms both its worktree registration and recorded branch are gone.
func sessionWorkspaceRemoved(ctx context.Context, session contracts.Session, project contracts.Project) (bool, error) {
	info, err := os.Stat(session.CWD)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("session worktree: %w", err)
	}
	if !info.IsDir() {
		return false, errors.New("session worktree path is no longer a directory")
	}
	if !linkedSessionWorkspace(session, project) {
		return false, nil
	}
	if _, err := os.Lstat(filepath.Join(session.CWD, ".git")); err == nil {
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("session worktree metadata: %w", err)
	}
	probe, cancel := context.WithTimeout(ctx, runSourceTimeout)
	defer cancel()
	trees, err := gitOutput(probe, project.Path, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return false, err
	}
	for _, field := range strings.Split(trees, "\x00") {
		if path, ok := strings.CutPrefix(field, "worktree "); ok && sameCheckoutPath(path, session.CWD) {
			return false, nil
		}
	}
	if session.Branch == "" {
		return false, nil
	}
	_, err = gitOutput(probe, project.Path, "show-ref", "--verify", "--quiet", "refs/heads/"+session.Branch)
	if gitSourceExitOne(err) {
		return true, nil
	}
	return false, err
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
	removed, err := sessionWorkspaceRemoved(ctx, session, project)
	if err != nil {
		return session, err
	}
	if !removed {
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
	if !allowMove {
		return session, errors.New("session worktree has been removed")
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
	next, err := e.prepareSessionWorkspaceLocked(context.Background(), session, !session.ManagedExecution())
	return next.CWD, err
}
