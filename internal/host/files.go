package host

import (
	"context"
	"errors"
	"gcode/internal/workspace"
	"slices"
	"strings"

	"gcode/internal/contracts"
)

func (e *Host) fileCommandLocked(command contracts.ChangeFile) (string, error) {
	index := slices.IndexFunc(e.state.Files, func(file contracts.File) bool { return file.ID == command.ID })
	projectID := command.ProjectID
	if index >= 0 {
		projectID = e.state.Files[index].ProjectID
	}
	projectIndex := slices.IndexFunc(e.state.Projects, func(project contracts.Project) bool { return project.ID == projectID })
	if projectIndex < 0 {
		return "", errors.New("project not found")
	}
	project := e.state.Projects[projectIndex]
	var file contracts.File
	if index >= 0 {
		file = e.state.Files[index]
	}
	var result workspace.ChangeResult
	err := e.withStateUnlocked(true, func() error {
		var err error
		result, err = e.Change(command, project, file, index >= 0)
		return err
	})
	if err != nil {
		return "", err
	}
	if result.Updated || result.Removed {
		e.state.Files = slices.Clone(e.state.Files)
	}
	if result.Updated {
		e.state.Files[index] = result.File
	}
	if result.Removed {
		e.state.Files = slices.DeleteFunc(e.state.Files, func(candidate contracts.File) bool {
			return candidate.ID == file.ID || (file.Kind == "directory" && candidate.ProjectID == project.ID &&
				strings.HasPrefix(candidate.Path, file.Path+"/"))
		})
	}
	if result.Refresh {
		e.startProjectFilesLocked(project)
	}
	return project.ID, nil
}

func (e *Host) SearchWorkspace(ctx context.Context, request contracts.WorkspaceSearchRequest) (contracts.WorkspaceSearchResult, error) {
	if err := ctx.Err(); err != nil {
		return contracts.WorkspaceSearchResult{}, err
	}
	e.mu.Lock()
	index := workspace.IndexFiles(&e.state, request)
	e.mu.Unlock()
	return e.Search(ctx, index, request)
}
