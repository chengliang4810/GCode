package engine

import (
	"errors"
	"slices"
	"time"

	"gcode/internal/contracts"
)

func (e *Engine) deleteSessionLocked(id string) error {
	if e.state.SessionIndex(id) < 0 {
		return nil
	}
	return e.deleteConversationsLocked([]string{id}, time.Now())
}

func conversationOwners(sessions []contracts.Session, roots []string) map[string]string {
	children := make(map[string][]string)
	for _, s := range sessions {
		if s.ParentSessionID != "" {
			children[s.ParentSessionID] = append(children[s.ParentSessionID], s.ID)
		}
	}
	owners := make(map[string]string, len(roots))
	pending := slices.Clone(roots)
	for _, id := range roots {
		owners[id] = id
	}
	for len(pending) > 0 {
		parent := pending[0]
		pending = pending[1:]
		for _, id := range children[parent] {
			if owners[id] != "" {
				continue
			}
			owners[id] = owners[parent]
			pending = append(pending, id)
		}
	}
	return owners
}

func (e *Engine) deleteConversationsLocked(ids []string, now time.Time) error {
	deleted := conversationOwners(e.state.Sessions, ids)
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
