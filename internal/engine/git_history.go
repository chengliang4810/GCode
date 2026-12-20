package engine

import (
	"context"
	"errors"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
)

func (e *Engine) gitScopeLocked(ctx context.Context, request contracts.GitHistoryRequest) (projectID, directory string, err error) {
	if err := e.checkLocked(ctx); err != nil {
		return "", "", err
	}
	if request.SessionID != "" {
		index := e.state.SessionIndex(request.SessionID)
		if index < 0 {
			return "", "", errors.New("session not found")
		}
		session := e.state.Sessions[index]
		if request.ProjectID != "" && session.ProjectID != request.ProjectID {
			return "", "", errors.New("session belongs to a different project")
		}
		projectID, directory = session.ProjectID, session.CWD
	} else {
		for _, project := range e.state.Projects {
			if project.ID == request.ProjectID {
				projectID, directory = project.ID, project.Path
				break
			}
		}
	}
	if directory == "" {
		return "", "", errors.New("working directory is unavailable")
	}
	return projectID, directory, nil
}

func (e *Engine) ListGitHistory(ctx context.Context, request contracts.GitHistoryRequest) (contracts.GitHistoryResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	e.mu.Lock()
	_, directory, err := e.gitScopeLocked(ctx, request)
	e.mu.Unlock()
	if err != nil {
		return contracts.GitHistoryResult{}, err
	}
	return gitworkspace.History(ctx, directory)
}

func (e *Engine) GitStatus(ctx context.Context, request contracts.GitHistoryRequest) (contracts.GitStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	e.mu.Lock()
	_, directory, err := e.gitScopeLocked(ctx, request)
	e.mu.Unlock()
	if err != nil {
		return contracts.GitStatus{}, err
	}
	return gitworkspace.Status(ctx, directory)
}

func (e *Engine) CommitGit(ctx context.Context, request contracts.GitCommitRequest) (contracts.GitCommitResult, error) {
	e.mu.Lock()
	projectID, directory, err := e.gitScopeLocked(ctx, request.Scope)
	if err != nil {
		e.mu.Unlock()
		return contracts.GitCommitResult{}, err
	}
	for id := range e.runs {
		if index := e.state.SessionIndex(id); index >= 0 && gitworkspace.SameRecordedPath(e.state.Sessions[index].CWD, directory) {
			e.mu.Unlock()
			return contracts.GitCommitResult{}, errors.New("wait for the active agent to finish before committing")
		}
	}
	job, finish, err := e.git.Begin(ctx, projectID, gitworkspace.Exclusive, "")
	e.mu.Unlock()
	if err != nil {
		return contracts.GitCommitResult{}, err
	}
	defer finish()
	result, err := gitworkspace.Commit(job, directory, request)
	if err != nil {
		return contracts.GitCommitResult{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, project := range e.state.Projects {
		if project.ID == projectID {
			e.scheduleProjectFilesLocked(project)
			break
		}
	}
	return result, nil
}
