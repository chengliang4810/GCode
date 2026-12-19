package engine

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

func (e *Engine) CreateProject(ctx context.Context, command contracts.CreateProject) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		create := command.ProjectCreate
		path, err := filepath.Abs(create.Path)
		if err != nil {
			return err
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errors.New("choose a project directory")
		}
		for _, project := range e.state.Projects {
			if project.Path == path {
				return errors.New("project already exists")
			}
		}
		name := strings.TrimSpace(create.Name)
		if name == "" {
			name = filepath.Base(path)
		}
		e.state.Projects = append(e.state.Projects, contracts.Project{ID: contracts.NewID("project"), Name: name, Path: path, DeviceID: "local", Icon: "folder", FilesState: contracts.LoadLoading})
		tx.afterCommit = func() {
			e.Files.SetProjects(e.state.Projects)
			e.startProjectFilesLocked(e.state.Projects[len(e.state.Projects)-1])
		}
		return tx.commit(contracts.Event{Kind: contracts.EventStateChanged})
	})
}

func (e *Engine) RenameProject(ctx context.Context, command contracts.RenameProject) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		i := slices.IndexFunc(e.state.Projects, func(p contracts.Project) bool { return p.ID == command.ID })
		if i < 0 {
			return errors.New("project not found")
		}
		e.state.Projects[i].Name = strings.TrimSpace(command.Name)
		return tx.commit(contracts.Event{Kind: contracts.EventStateChanged})
	})
}

func (e *Engine) DeleteProject(ctx context.Context, command contracts.DeleteProject) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		e.state.Projects = slices.DeleteFunc(e.state.Projects, func(p contracts.Project) bool { return p.ID == command.ID })
		e.state.Files = slices.DeleteFunc(e.state.Files, func(f contracts.File) bool { return f.ProjectID == command.ID })
		tx.afterCommit = func() {
			e.Files.SetProjects(e.state.Projects)
			for _, session := range tx.before.Sessions {
				if command.ID != "" && session.ProjectID == command.ID {
					if err := storage.RemoveSessionLogs(e.storage, session.ID); err != nil {
						log.Printf("remove project %q session %q logs: %v", command.ID, session.ID, err)
					}
				}
			}
			if scan := e.projectScans[command.ID]; scan != nil {
				scan.cancel()
				delete(e.projectScans, command.ID)
			}
		}
		return tx.commit(contracts.Event{Kind: contracts.EventStateChanged})
	})
}

func (e *Engine) RefreshProjectFiles(ctx context.Context, command contracts.RefreshProjectFiles) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		if !slices.ContainsFunc(e.state.Projects, func(p contracts.Project) bool { return p.ID == command.ID }) {
			return errors.New("project not found")
		}
		tx.afterCommit = func() {
			for _, project := range e.state.Projects {
				if project.ID == command.ID {
					e.startProjectFilesLocked(project)
					break
				}
			}
		}
		return tx.commit(contracts.Event{Kind: contracts.EventStateChanged})
	})
}

func (e *Engine) ChangeFile(ctx context.Context, command contracts.ChangeFile) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		if err := e.fileCommandLocked(command); err != nil {
			return err
		}
		return tx.commit(contracts.Event{Kind: contracts.EventStateChanged})
	})
}

func (e *Engine) CreateTerminal(ctx context.Context, command contracts.CreateTerminal) error {
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		return e.createTerminalLocked(command)
	})
}

func (e *Engine) CloseTerminal(ctx context.Context, command contracts.CloseTerminal) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		cleanup, err := e.closeTerminalLocked(command.ID)
		if cleanup != nil {
			e.wg.Add(1)
			tx.afterUnlock = append(tx.afterUnlock, func() {
				defer e.wg.Done()
				cleanup()
			})
		}
		return err
	})
}

func (e *Engine) UpdateTerminal(ctx context.Context, command contracts.UpdateTerminal) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.terminalCommand(ctx, command, true)
}

func (e *Engine) ChangeGitRef(ctx context.Context, command contracts.ChangeGitRef) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.gitCommand(ctx, command)
}
