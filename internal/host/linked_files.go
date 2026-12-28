package host

import (
	"context"
	"errors"
	"gcode/internal/workspace"
	"slices"
	"strings"

	"gcode/internal/contracts"
)

var (
	_ contracts.LinkedFileService          = (*Host)(nil)
	_ contracts.WorkspaceLinkedFileService = (*Host)(nil)
)

func (e *Host) ReadLinkedFile(ctx context.Context, request contracts.LinkedFileRequest) (contracts.LinkedFileResult, error) {
	return e.readLinkedFile(ctx, request, false)
}

func (e *Host) ReadWorkspaceLinkedFile(ctx context.Context, request contracts.LinkedFileRequest) (contracts.LinkedFileResult, error) {
	if request.SessionID == "" {
		return contracts.LinkedFileResult{}, errors.New("a source session is required")
	}
	return e.readLinkedFile(ctx, request, true)
}

func (e *Host) readLinkedFile(ctx context.Context, request contracts.LinkedFileRequest, confined bool) (contracts.LinkedFileResult, error) {
	var result contracts.LinkedFileResult
	if request.Path == "" || len(request.Path) > 32<<10 || strings.ContainsRune(request.Path, 0) {
		return result, errors.New("invalid linked file path")
	}
	// Copy ownership metadata; filesystem reads and image validation happen
	// outside the core lock so opening a file does not stop model events.
	e.mu.Lock()
	if err := e.checkLocked(ctx); err != nil {
		e.mu.Unlock()
		return result, err
	}
	var session contracts.Session
	if request.SessionID != "" {
		index := e.state.SessionIndex(request.SessionID)
		if index < 0 {
			e.mu.Unlock()
			return result, errors.New("source session not found")
		}
		if err := e.journal.EnsureLoaded(request.SessionID); err != nil {
			e.mu.Unlock()
			return result, err
		}
		session = e.state.Sessions[index]
	}
	var project contracts.Project
	for _, candidate := range e.state.Projects {
		if candidate.ID == session.ProjectID {
			project = candidate
			break
		}
	}
	files := slices.Clone(e.state.Files)
	rootID := e.storage.ActiveRootID()
	if request.SessionID != "" {
		rootID = session.StorageRootID
	}
	dataRoot, err := e.storage.Resolve(rootID)
	e.evictIdleSessionsLocked()
	e.mu.Unlock()
	if err != nil {
		return result, err
	}

	result, err = e.ReadLink(ctx, request, workspace.LinkSource{Confined: confined, Session: session, Project: project, Files: files, DataRoot: dataRoot, RootID: rootID})
	if err != nil {
		return contracts.LinkedFileResult{}, err
	}
	file := result.File
	if file.Kind == contracts.FileExternal || file.Kind == contracts.FilePreview {
		return result, nil
	}
	e.mu.Lock()
	err = e.checkLocked(ctx)
	if err == nil && file.ProjectID != "" {
		sessionIndex := e.state.SessionIndex(request.SessionID)
		projectIndex := slices.IndexFunc(e.state.Projects, func(candidate contracts.Project) bool {
			return candidate.ID == project.ID && candidate.Path == project.Path
		})
		index := slices.IndexFunc(e.state.Files, func(candidate contracts.File) bool {
			return candidate.ID == file.ID && candidate.ProjectID == file.ProjectID && candidate.Path == file.Path
		})
		file.DocumentBranch = project.Branch
		if index >= 0 && e.state.Files[index].DocumentBranch == project.Branch {
			file.DocumentID = e.state.Files[index].DocumentID
		}
		if file.DocumentID == "" {
			file.DocumentID = contracts.NewID("document")
		}
		result.File = file
		if projectIndex < 0 || e.state.Projects[projectIndex].Branch != project.Branch || sessionIndex < 0 || e.state.Sessions[sessionIndex].CWD != session.CWD ||
			e.state.Sessions[sessionIndex].ProjectID != session.ProjectID {
			err = errors.New("linked file project changed while reading")
		} else if index < 0 || e.state.Files[index] != file {
			e.state.Files = slices.Clone(e.state.Files)
			if index < 0 {
				e.state.Files = append(e.state.Files, file)
			} else {
				e.state.Files[index] = file
			}
			// Publish the authoritative loaded buffer before returning it.
			// Later message deltas use this snapshot's Files projection, so
			// they cannot restore an older unloaded/empty file in the client.
			e.publishLocked(contracts.Event{Kind: contracts.EventFileRead, SessionID: request.SessionID})
		}
	}
	e.mu.Unlock()
	if err != nil {
		return contracts.LinkedFileResult{}, err
	}
	return result, nil
}
