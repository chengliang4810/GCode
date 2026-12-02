package engine

import (
	"context"
	"errors"
	"time"

	"gcode/internal/contracts"
)

func (e *Engine) ListSessionFiles(ctx context.Context, request contracts.SessionFilesRequest) (contracts.SessionFilesResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	session, err := e.sessionFileWorkspace(ctx, request.SessionID)
	if err != nil {
		return contracts.SessionFilesResult{}, err
	}
	files, err := collectProjectFiles(ctx, contracts.Project{ID: "session:" + session.ID, Path: session.CWD})
	for i := range files {
		files[i].ProjectID = session.ProjectID
		files[i].ReadOnly = true
	}
	return contracts.SessionFilesResult{Root: session.CWD, Files: files}, err
}

func (e *Engine) sessionFileWorkspace(ctx context.Context, sessionID string) (contracts.Session, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return contracts.Session{}, err
	}
	index := e.sessionIndex(sessionID)
	if index < 0 {
		return contracts.Session{}, errors.New("session not found")
	}
	session := e.state.Sessions[index]
	if session.CWD == "" {
		return contracts.Session{}, errors.New("session working directory is unavailable")
	}
	return session, nil
}
