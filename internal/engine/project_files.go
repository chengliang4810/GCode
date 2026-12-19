package engine

import (
	"gcode/internal/gitworkspace"
	"gcode/internal/workspace"
	"log"
	"slices"
	"time"

	"gcode/internal/contracts"
)

func (e *Engine) scheduleProjectFilesLocked(project contracts.Project) {
	e.scanProjectLocked(project, 100*time.Millisecond)
}

func (e *Engine) startProjectFilesLocked(project contracts.Project) {
	e.scanProjectLocked(project, 0)
}

func (e *Engine) scanProjectLocked(project contracts.Project, delay time.Duration) {
	if e.closed {
		return
	}
	i := slices.IndexFunc(e.state.Projects, func(p contracts.Project) bool { return p.ID == project.ID && p.Path == project.Path })
	if i < 0 {
		return
	}
	scan := e.projectScans.Begin(e.background, project.ID, delay)
	if scan == nil {
		return
	}
	e.state.Projects[i].FilesState = contracts.LoadLoading
	e.state.Projects[i].FilesError = ""
	e.wg.Go(func() {
		ctx, cancel := scan.Wait()
		defer cancel()
		if ctx.Err() != nil {
			return
		}
		repository, _ := gitworkspace.Inspect(ctx, project.Path)
		files, scanErr := workspace.Scan(ctx, project)
		e.mu.Lock()
		defer e.mu.Unlock()
		current, rescan := e.projectScans.Finish(project.ID, scan)
		if e.closed || !current {
			return
		}
		index := slices.IndexFunc(e.state.Projects, func(p contracts.Project) bool {
			return p.ID == project.ID && p.Path == project.Path
		})
		if index < 0 {
			return
		}
		repository.Apply(&e.state, project.ID)
		if files != nil || scanErr == nil {
			e.state.Files = workspace.MergeFiles(e.state.Files, project, files)
		}
		e.state.Projects[index].FilesState = contracts.LoadReady
		if scanErr != nil {
			e.state.Projects[index].FilesState = contracts.LoadError
			e.state.Projects[index].FilesError = scanErr.Error()
			log.Printf("project file loading failed: project=%s path=%q: %v", project.ID, project.Path, scanErr)
		}
		if err := e.persistLocked(); err != nil {
			e.state.Projects[index].FilesState = contracts.LoadError
			e.state.Projects[index].FilesError = "Cannot save project metadata: " + err.Error()
			log.Printf("project file loading persistence failed: project=%s: %v", project.ID, err)
		}
		if rescan {
			e.scheduleProjectFilesLocked(project)
		}
		e.publishLocked(contracts.Event{Kind: contracts.EventProjectFilesChanged, ResourceID: project.ID})
	})
}
