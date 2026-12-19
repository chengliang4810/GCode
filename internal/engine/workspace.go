package engine

import (
	"context"
	"errors"
	"path/filepath"
)

func (e *Engine) workspaceRoot(ctx context.Context, projectID, sessionID string) (string, string, error) {
	if sessionID != "" {
		session, err := e.sessionFileWorkspace(ctx, sessionID)
		if err != nil {
			return "", "", err
		}
		if !filepath.IsAbs(session.CWD) {
			return "", "", errors.New("session working directory is not absolute")
		}
		return session.CWD, session.ProjectID, nil
	}
	if projectID == "" {
		return "", "", errors.New("a workspace scope is required")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return "", "", err
	}
	for _, project := range e.state.Projects {
		if project.ID == projectID && project.Path != "" {
			return project.Path, project.ID, nil
		}
	}
	return "", "", errors.New("project folder is unavailable")
}
