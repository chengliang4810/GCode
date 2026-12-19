package engine

import (
	"errors"
	sessions "gcode/internal/session"
	"time"

	"gcode/internal/contracts"
)

func (e *Engine) deleteSessionLocked(id string) error {
	if e.state.SessionIndex(id) < 0 {
		return nil
	}
	return e.deleteConversationsLocked([]string{id}, time.Now())
}

func (e *Engine) deleteConversationsLocked(ids []string, now time.Time) error {
	deleted := sessions.ConversationOwners(e.state.Sessions, ids)
	for key, run := range e.runs {
		if deleted[key] != "" {
			return errors.New("stop the session before deleting it")
		}
		if run.subagent != nil && deleted[run.subagent.parentSessionID] != "" {
			return errors.New("stop active subagents before deleting their parent session")
		}
	}
	before := e.journal.Checkpoint()
	removed := e.journal.StageDeletion(deleted)
	var treesChanged bool
	for _, session := range before.Sessions {
		if deleted[session.ID] != "" && e.releaseWorktreeLocked(session, now) {
			treesChanged = true
		}
	}
	if err := e.persistLocked(); err != nil {
		if e.journal.Rollback(before) {
			e.publishLocked(contracts.Event{Kind: contracts.EventStorageUnavailable})
		}
		for key := range deleted {
			delete(e.journal.PendingCleanup, key)
		}
		return err
	}
	terminals := e.terminals.Detach(before.Terminals, deleted)
	for _, key := range removed {
		job := sessionCleanup{id: key, Cleanup: e.journal.PendingCleanup[key], terminals: terminals[key]}
		e.cancelNamingLocked(key)
		delete(e.taskModels, key)
		delete(e.journal.Transcripts, key)
		delete(e.journal.Dirty, key)
		e.journal.Evict(key)
		delete(e.hookFiles, key)
		job.owner = e.sessionTools[key]
		delete(e.sessionTools, key)
		e.enqueueSessionCleanupLocked(job)
		delete(e.runtimes, key)
	}
	e.wg.Go(func() {
		for id := range deleted {
			e.mcpSessions.Release(id)
		}
	})
	e.publishLocked(contracts.Event{Kind: contracts.EventSessionDeleted})
	if treesChanged {
		e.publishLocked(contracts.Event{Kind: contracts.EventGitRefsChanged})
	}
	return nil
}
