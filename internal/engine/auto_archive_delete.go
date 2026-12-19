package engine

import (
	"errors"
	"maps"
	"slices"
	"time"

	"gcode/internal/contracts"
)

func (e *Engine) deleteSessionLocked(id string) error {
	if e.sessionIndex(id) < 0 {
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
	before := contracts.CloneSnapshot(e.state)
	dirty := maps.Clone(e.sessionDirty)
	if e.pendingSessionCleanup == nil {
		e.pendingSessionCleanup = make(map[string]sessionCleanupRecord)
	}
	jobs := make([]sessionCleanup, 0, len(deleted))
	for _, session := range e.state.Sessions {
		if deleted[session.ID] == "" {
			continue
		}
		job := e.newSessionCleanupLocked(session)
		jobs = append(jobs, job)
		e.pendingSessionCleanup[session.ID] = job.sessionCleanupRecord
		if session.ManagedExecution() && deleted[session.ParentSessionID] == "" {
			e.markSessionDirtyLocked(session.ParentSessionID)
		}
		delete(e.state.Messages, session.ID)
		delete(e.state.ContextUsage, session.ID)
	}
	e.state.Sessions = slices.DeleteFunc(e.state.Sessions, func(s contracts.Session) bool { return deleted[s.ID] != "" })
	e.state.ModelRequests = slices.DeleteFunc(e.state.ModelRequests, func(r contracts.ModelRequest) bool { return deleted[r.SessionID] != "" })
	e.state.Runs = slices.DeleteFunc(e.state.Runs, func(r contracts.Run) bool { return deleted[r.SessionID] != "" })
	e.state.Changes = slices.DeleteFunc(e.state.Changes, func(c contracts.Change) bool { return deleted[c.SessionID] != "" })
	e.state.Queue = slices.DeleteFunc(e.state.Queue, func(q contracts.QueuedMessage) bool { return deleted[q.SessionID] != "" })
	var treesChanged bool
	for _, session := range before.Sessions {
		if deleted[session.ID] != "" && e.releaseWorktreeLocked(session, now) {
			treesChanged = true
		}
	}
	if err := e.persistLocked(); err != nil {
		e.state, e.sessionDirty = before, dirty
		for key := range deleted {
			delete(e.pendingSessionCleanup, key)
		}
		return err
	}
	for _, job := range jobs {
		key := job.id
		e.cancelNamingLocked(key)
		delete(e.history, key)
		delete(e.context, key)
		delete(e.prompts, key)
		delete(e.taskModels, key)
		delete(e.loadedSessions, key)
		delete(e.sessionDirty, key)
		if e.performance.encoding != nil {
			delete(e.performance.encoding.sessions, key)
			delete(e.performance.encoding.forks, key)
			delete(e.performance.encoding.navigation, key)
		}
		e.performance.hookMu.Lock()
		delete(e.performance.hookTranscripts, key)
		e.performance.hookMu.Unlock()
		job.owner = e.sessionTools[key]
		delete(e.sessionTools, key)
		e.enqueueSessionCleanupLocked(job)
		delete(e.sessionHookOnce, key)
		delete(e.sessionStarted, key)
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
