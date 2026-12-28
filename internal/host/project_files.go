package host

import (
	"log"
	"reflect"
	"slices"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"gcode/internal/workspace"
)

func (e *Host) scheduleProjectFilesLocked(project contracts.Project) {
	e.scanProjectLocked(project, 100*time.Millisecond)
}

func (e *Host) startProjectFilesLocked(project contracts.Project) {
	e.scanProjectLocked(project, 0)
}

func (e *Host) scanProjectLocked(project contracts.Project, delay time.Duration) {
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
	if delay == 0 {
		e.state.Projects[i].FilesState = contracts.LoadLoading
		e.state.Projects[i].FilesError = ""
	}
	before := gitworkspace.Observe(e.state.Projects[i])
	base := e.profileLocked()
	previous := e.state.Projects[i].ModelChoices
	e.wg.Go(func() {
		ctx, cancel := scan.Wait()
		defer cancel()
		if ctx.Err() != nil {
			return
		}
		options := base.Choices(e.storage.ConfigDirectory(), project.Path)
		e.mu.Lock()
		if !e.closed && ctx.Err() == nil && reflect.DeepEqual(base.Providers, e.providers) {
			for j, p := range e.state.Projects {
				if p.ID == project.ID && p.Path == project.Path && p.ModelChoices == previous {
					e.applyProjectChoicesLocked(j, options)
					break
				}
			}
		}
		e.mu.Unlock()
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
		if repository != nil && !before.Apply(repository, &e.state) {
			rescan = true
		}
		if files != nil || scanErr == nil {
			e.state.Files = workspace.MergeFiles(e.state.Files, e.state.Projects[index], files)
		}
		e.state.Projects[index].FilesState = contracts.LoadReady
		e.state.Projects[index].FilesError = ""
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
