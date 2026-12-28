package host

import (
	"context"
	"errors"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"gcode/internal/workspace"
)

func (e *Host) fileCommandLocked(command contracts.ChangeFile) (string, error) {
	index := slices.IndexFunc(e.state.Files, func(file contracts.File) bool {
		if command.Action == contracts.FileSave && command.DocumentID != "" {
			return file.DocumentID == command.DocumentID
		}
		return file.ID == command.ID
	})
	projectID := command.ProjectID
	if index >= 0 {
		projectID = e.state.Files[index].ProjectID
	}
	projectIndex := slices.IndexFunc(e.state.Projects, func(project contracts.Project) bool { return project.ID == projectID })
	if projectIndex < 0 {
		return "", errors.New("project not found")
	}
	project := e.state.Projects[projectIndex]
	// A branch switch takes exclusive access. Keep it out of the gap
	// between checking the document identity and committing the file.
	job := e.background
	if command.Action == contracts.FileSave || command.Action == contracts.FileRename {
		ctx, finish, err := e.git.Begin(e.background, project.ID, gitworkspace.Read, "")
		if err != nil {
			return "", err
		}
		job = ctx
		defer finish()
	}
	var file contracts.File
	if index >= 0 {
		file = e.state.Files[index]
		if command.Action == contracts.FileSave && file.DocumentID != "" && file.DocumentBranch != project.Branch {
			return "", errors.New("file belongs to another branch")
		}
		if command.Action == contracts.FileRename {
			if err := workspace.CheckRenameDestination(e.state.Files, file, command.Name); err != nil {
				return "", err
			}
		}
	}
	var result workspace.ChangeResult
	err := e.withStateUnlocked(true, func() error {
		if command.Action == contracts.FileSave && file.DocumentBranch != "" {
			head, err := gitworkspace.Output(job, project.Path, "symbolic-ref", "--quiet", "HEAD")
			if err != nil || head != "refs/heads/"+file.DocumentBranch {
				return errors.New("file branch changed before saving")
			}
		}
		var err error
		result, err = e.Change(command, project, file, index >= 0)
		return err
	})
	if err != nil {
		return "", err
	}
	if result.Updated || result.Removed || result.RenamedTo != "" {
		e.state.Files = slices.Clone(e.state.Files)
	}
	if result.Updated {
		if result.File.Loaded && (result.File.DocumentID == "" || result.File.DocumentBranch != project.Branch) {
			result.File.DocumentID = contracts.NewID("document")
			result.File.DocumentBranch = project.Branch
		}
		e.state.Files[index] = result.File
	}
	if result.RenamedTo != "" {
		workspace.RenameFiles(e.state.Files, file, result.RenamedTo)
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
