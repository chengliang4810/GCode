package host

import (
	"context"
	"errors"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
)

type gitScope struct {
	projectID, directory string
	binding              gitworkspace.WorktreeBinding
}

func (e *Host) gitScopeLocked(ctx context.Context, request contracts.GitHistoryRequest) (gitScope, error) {
	var scope gitScope
	if err := e.checkLocked(ctx); err != nil {
		return scope, err
	}
	if request.SessionID != "" {
		index := e.state.SessionIndex(request.SessionID)
		if index < 0 {
			return scope, errors.New("session not found")
		}
		session := e.state.Sessions[index]
		if request.ProjectID != "" && session.ProjectID != request.ProjectID {
			return scope, errors.New("session belongs to a different project")
		}
		scope = gitScope{session.ProjectID, session.CWD, gitworkspace.SessionBinding(session)}
	} else {
		for _, project := range e.state.Projects {
			if project.ID == request.ProjectID {
				scope.projectID, scope.directory = project.ID, project.Path
				scope.binding = gitworkspace.ProjectBinding(project)
				break
			}
		}
	}
	if scope.directory == "" {
		return scope, errors.New("working directory is unavailable")
	}
	return scope, nil
}

func (e *Host) gitReadScope(ctx context.Context, request contracts.GitHistoryRequest) (gitScope, error) {
	e.mu.Lock()
	scope, err := e.gitScopeLocked(ctx, request)
	e.mu.Unlock()
	if err != nil {
		return scope, err
	}
	return scope, scope.binding.Verify(ctx, scope.directory)
}

func (e *Host) ListGitHistory(ctx context.Context, request contracts.GitHistoryRequest) (contracts.GitHistoryResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	scope, err := e.gitReadScope(ctx, request)
	if err != nil {
		return contracts.GitHistoryResult{}, err
	}
	history, err := gitworkspace.History(ctx, scope.directory)
	if err == nil {
		err = scope.binding.Verify(ctx, scope.directory)
	}
	if err != nil {
		return contracts.GitHistoryResult{}, err
	}
	return history, nil
}

func (e *Host) GitStatus(ctx context.Context, request contracts.GitHistoryRequest) (contracts.GitStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	scope, err := e.gitReadScope(ctx, request)
	if err != nil {
		return contracts.GitStatus{}, err
	}
	status, err := gitworkspace.Status(ctx, scope.directory)
	if err == nil {
		err = scope.binding.Verify(ctx, scope.directory)
	}
	if err != nil {
		return contracts.GitStatus{}, err
	}
	return status, nil
}

func (e *Host) CommitGit(ctx context.Context, request contracts.GitCommitRequest) (contracts.GitCommitResult, error) {
	e.mu.Lock()
	scope, err := e.gitScopeLocked(ctx, request.Scope)
	e.mu.Unlock()
	if err != nil {
		return contracts.GitCommitResult{}, err
	}
	probe, cancel := context.WithTimeout(ctx, gitworkspace.SourceTimeout)
	target, err := gitworkspace.ResolveWorktree(probe, scope.directory)
	cancel()
	if err != nil {
		return contracts.GitCommitResult{}, err
	}
	if scope.binding.ID != "" && scope.binding.ID != target.ID {
		return contracts.GitCommitResult{}, gitworkspace.ErrWorktreeChanged
	}

	// Publish the reservation and capture already admitted runs under the
	// same gate as acceptExecutionLocked. Git and hooks run outside the gate.
	e.mu.Lock()
	current, err := e.gitScopeLocked(ctx, request.Scope)
	if err != nil || current != scope {
		e.mu.Unlock()
		if err == nil {
			err = errors.New("the checkout changed, refresh before committing")
		}
		return contracts.GitCommitResult{}, err
	}
	active := make(map[string]struct{}, len(e.runs))
	for id := range e.runs {
		if index := e.state.SessionIndex(id); index >= 0 {
			active[e.state.Sessions[index].CWD] = struct{}{}
		}
	}
	job, finish, err := e.git.BeginCommit(ctx, scope.projectID, target.Root)
	e.mu.Unlock()
	if err != nil {
		return contracts.GitCommitResult{}, err
	}
	defer finish()
	for cwd := range active {
		busy, err := gitworkspace.InCommitWorktree(job, target.Root, cwd)
		if err != nil {
			return contracts.GitCommitResult{}, err
		}
		if busy {
			return contracts.GitCommitResult{}, errors.New("wait for the active agent to finish before committing")
		}
	}
	if err := target.Verify(job, scope.directory); err != nil {
		return contracts.GitCommitResult{}, err
	}
	result, err := gitworkspace.Commit(job, target.Root, request)
	if err != nil {
		return contracts.GitCommitResult{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, project := range e.state.Projects {
		if project.ID == scope.projectID {
			e.scheduleProjectFilesLocked(project)
			break
		}
	}
	return result, nil
}

func (e *Host) GitPatch(ctx context.Context, request contracts.GitPatchRequest) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	scope, err := e.gitReadScope(ctx, request.Scope)
	if err != nil {
		return "", err
	}
	patch, err := gitworkspace.CommitPatch(ctx, scope.directory, request.SHA)
	if err == nil {
		err = scope.binding.Verify(ctx, scope.directory)
	}
	if err != nil {
		return "", err
	}
	return patch, nil
}
