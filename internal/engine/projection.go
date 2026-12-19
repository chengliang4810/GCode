package engine

import (
	"gcode/internal/contracts"
)

func (e *Engine) projectSectionsLocked(domains []contracts.Domain, sessionIDs []string) *contracts.Sections {
	update := contracts.SelectSections(e.state, domains, sessionIDs)
	if update.Replaces(contracts.DomainBackgroundTasks) {
		e.projectTasksLocked(&update.State, sessionIDs)
	}
	return update
}

func (e *Engine) snapshotLocked(sessionIDs ...string) contracts.Snapshot {
	return contracts.CloneSnapshot(e.snapshotProjectionLocked(sessionIDs...))
}

func (e *Engine) snapshotProjectionLocked(sessionIDs ...string) contracts.Snapshot {
	snapshot := contracts.SessionProjection(e.state, sessionIDs)
	snapshot.UserResources.FileAgents = e.fileSubagentProjectionLocked()
	e.projectTasksLocked(&snapshot, sessionIDs)
	return snapshot
}

func (e *Engine) projectTasksLocked(snapshot *contracts.Snapshot, sessionIDs []string) {
	for _, sessionID := range sessionIDs {
		if owner := e.sessionTools[sessionID]; owner != nil {
			for _, task := range owner.tasks.List() {
				task.SessionID = sessionID
				snapshot.BackgroundTasks = append(snapshot.BackgroundTasks, task)
			}
		}
	}
}
