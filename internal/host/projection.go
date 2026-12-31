package host

import (
	"gcode/internal/contracts"
	"gcode/internal/projection"
	"gcode/internal/transcript"
)

func (e *Host) projectSectionsLocked(domains []contracts.Domain, sessionIDs []string) *projection.Sections {
	update := projection.SelectSections(e.state, domains, sessionIDs)
	e.projectSessionActivityLocked(update.State.Sessions)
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
	snapshot := projection.ForSessions(e.state, sessionIDs)
	e.projectSessionActivityLocked(snapshot.Sessions)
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

// Only the glyph crosses the subscription boundary for unopened conversations.
func (e *Host) projectActivityLocked(event *contracts.Event) {
	if event.Kind != contracts.EventMessageChanged && event.Kind != contracts.EventMessageDelta {
		return
	}
	run := e.runs[event.SessionID]
	if run == nil || run.ID != event.RunID {
		return
	}
	var block contracts.Block
	if event.Kind == contracts.EventMessageDelta {
		block.Kind = event.BlockKind
	} else {
		block = transcript.CurrentAction(e.state.Messages[event.SessionID], run.ID)
	}
	glyph := transcript.ActionGlyph(block)
	if glyph != run.ActivityGlyph {
		run.ActivityGlyph = glyph
		event.ActivityGlyph = glyph
	}
}

func (e *Host) projectSessionActivityLocked(sessions []contracts.Session) {
	for i := range sessions {
		if run := e.runs[sessions[i].ID]; run != nil && sessions[i].Status == contracts.AwaitingInput && run.Question != nil {
			sessions[i].PendingQuestionID = run.Question.ID()
		}
		if run := e.runs[sessions[i].ID]; run != nil && sessions[i].Status == contracts.Working {
			sessions[i].ActivityGlyph = run.ActivityGlyph
		}
	}
}
