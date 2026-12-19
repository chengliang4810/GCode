package engine

import (
	"context"
	"gcode/internal/workspace"
	"log"
	"slices"
	"time"

	"gcode/internal/contracts"
)

type projectScan struct {
	cancel context.CancelFunc
	rescan bool
	queued bool
}

// Automatic refreshes coalesce across a burst of parent/subagent settlements.
// A running collector is allowed to finish; one trailing pass observes writes
// accepted while it was collecting instead of repeatedly discarding its work.
func (e *Engine) scheduleProjectFilesLocked(project contracts.Project) {
	if e.closed {
		return
	}
	if scan := e.projectScans[project.ID]; scan != nil {
		if !scan.queued {
			scan.rescan = true
		}
		return
	}
	ctx, cancel := context.WithCancel(e.background)
	scan := &projectScan{cancel: cancel, queued: true}
	e.projectScans[project.ID] = scan
	for i := range e.state.Projects {
		if e.state.Projects[i].ID == project.ID {
			e.state.Projects[i].FilesState = contracts.LoadLoading
			e.state.Projects[i].FilesError = ""
			break
		}
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer cancel()
		timer := time.NewTimer(100 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.closed || e.projectScans[project.ID] != scan {
			return
		}
		delete(e.projectScans, project.ID)
		e.startProjectFilesLocked(project)
	}()
}

// The host owns accepted scans; a client disconnect does not cancel them.
// Collection never holds the engine mutex or participates in project creation.
func (e *Engine) startProjectFilesLocked(project contracts.Project) {
	if e.closed {
		return
	}
	if old := e.projectScans[project.ID]; old != nil {
		old.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	scan := &projectScan{cancel: cancel}
	e.projectScans[project.ID] = scan
	index := slices.IndexFunc(e.state.Projects, func(p contracts.Project) bool { return p.ID == project.ID })
	if index < 0 {
		cancel()
		delete(e.projectScans, project.ID)
		return
	}
	e.state.Projects[index].FilesState = contracts.LoadLoading
	e.state.Projects[index].FilesError = ""
	collect := e.projectScanner
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer cancel()
		repository, _ := inspectGit(ctx, project.Path)
		files, scanErr := collect(ctx, project)
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.closed || e.projectScans[project.ID] != scan {
			return
		}
		delete(e.projectScans, project.ID)
		index := slices.IndexFunc(e.state.Projects, func(p contracts.Project) bool {
			return p.ID == project.ID && p.Path == project.Path
		})
		if index < 0 {
			return
		}
		e.applyGitProjectLocked(project.ID, repository)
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
		if scan.rescan {
			e.scheduleProjectFilesLocked(project)
		}
		e.publishLocked(contracts.Event{Kind: contracts.EventProjectFilesChanged, ResourceID: project.ID})
	}()
}
