package host

import (
	"gcode/internal/contracts"
)

func (e *Host) projectSectionsLocked(domains []contracts.Domain, sessionIDs []string) *contracts.Sections {
	update := contracts.SelectSections(e.state, domains, sessionIDs)
	if update.Replaces(contracts.DomainSettings) {
		update.State.Settings = update.State.Settings.ClientView()
	}
	if update.Replaces(contracts.DomainUserResources) {
		update.State.UserResources.FileAgents = e.fileSubagentProjectionLocked()
	}
	if update.Replaces(contracts.DomainBackgroundTasks) {
		e.projectTasksLocked(&update.State, sessionIDs)
	}
	return update
}

func (e *Host) snapshotLocked(sessionIDs ...string) contracts.Snapshot {
	return contracts.CloneSnapshot(e.snapshotProjectionLocked(sessionIDs...))
}

func (e *Host) snapshotProjectionLocked(sessionIDs ...string) contracts.Snapshot {
	snapshot := contracts.SessionProjection(e.state, sessionIDs)
	snapshot.Settings = snapshot.Settings.ClientView()
	snapshot.UserResources.FileAgents = e.fileSubagentProjectionLocked()
	e.projectTasksLocked(&snapshot, sessionIDs)
	return snapshot
}

func (e *Host) projectTasksLocked(snapshot *contracts.Snapshot, sessionIDs []string) {
	for _, sessionID := range sessionIDs {
		if owner := e.sessionTools[sessionID]; owner != nil {
			for _, task := range owner.tasks.List() {
				task.SessionID = sessionID
				snapshot.BackgroundTasks = append(snapshot.BackgroundTasks, task)
			}
		}
	}
}
