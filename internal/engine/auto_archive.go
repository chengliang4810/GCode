package engine

import (
	"context"
	"log"
	"maps"
	"slices"
	"time"

	"gcode/internal/contracts"
)

const autoArchiveInterval = 5 * time.Minute

func (e *Engine) runAutoArchive() {
	e.scanAutoArchive(time.Now())
	e.wg.Done()
	ticker := time.NewTicker(autoArchiveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-e.done:
			return
		case now := <-ticker.C:
			e.scanAutoArchive(now)
		}
	}
}

type expiredWorktree struct {
	request  contracts.WorktreeRemoveRequest
	released time.Time
}

func (e *Engine) scanAutoArchive(now time.Time) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	settings := e.state.Settings.General
	if settings.AutoArchiveAfter != "" || settings.AutoDeleteAfter != "" {
		e.retireSessionsLocked(now, settings)
		e.evictIdleSessionsLocked()
	}
	var expired []expiredWorktree
	if settings.WorktreeCleanupAfter != "" {
		for _, project := range e.state.Projects {
			for _, tree := range project.Worktrees {
				if tree.StorageRootID == "" || !retentionDue(now, tree.ReleasedAt, settings.WorktreeCleanupAfter) || e.treeInUseLocked(tree) {
					continue
				}
				expired = append(expired, expiredWorktree{
					request: contracts.WorktreeRemoveRequest{ProjectID: project.ID, WorktreeID: tree.ID}, released: tree.ReleasedAt,
				})
			}
		}
	}
	e.mu.Unlock()
	for _, candidate := range expired {
		select {
		case <-e.done:
			return
		default:
		}
		if err := e.removeWorktree(context.Background(), candidate.request, candidate.released, now); err != nil {
			log.Printf("retained worktree %s: %v", candidate.request.WorktreeID, err)
		}
	}
}

func (e *Engine) retireSessionsLocked(now time.Time, settings contracts.GeneralSettings) {
	eligible := func(s contracts.Session) bool {
		if s.DeviceID != "local" || !s.TopLevel() || s.Pinned || s.Unread {
			return false
		}
		if s.Archived {
			return retentionDue(now, s.ArchivedAt, settings.AutoDeleteAfter)
		}
		return retentionDue(now, s.UpdatedAt, settings.AutoArchiveAfter)
	}
	protected := e.autoArchiveProtectedLocked()
	var candidates []string
	for _, s := range e.state.Sessions {
		if eligible(s) && !protected[s.ID] {
			candidates = append(candidates, s.ID)
		}
	}
	if len(candidates) == 0 {
		return
	}
	owners := conversationOwners(e.state.Sessions, candidates)
	for key, owner := range owners {
		if err := e.ensureSessionDataLocked(key); err != nil {
			log.Printf("retained unavailable conversation %s: %v", key, err)
			delete(owners, owner)
		}
	}
	protected = e.autoArchiveProtectedLocked()
	recentChildren := make(map[string]bool)
	for _, child := range e.state.Sessions {
		owner := owners[child.ID]
		if owner != "" && owner != child.ID && !retentionDue(now, child.UpdatedAt, settings.AutoArchiveAfter) {
			recentChildren[owner] = true
		}
	}
	dirty := maps.Clone(e.sessionDirty)
	previous := slices.Clone(e.state.Sessions)
	var archived, purge []string
	for index := range e.state.Sessions {
		s := &e.state.Sessions[index]
		if owners[s.ID] != s.ID || !eligible(*s) || protected[s.ID] {
			continue
		}
		if s.Archived {
			purge = append(purge, s.ID)
			continue
		}
		if recentChildren[s.ID] {
			continue
		}
		s.SetArchived(true, now)
		archived = append(archived, s.ID)
	}
	if len(archived) > 0 {
		if err := e.persistLocked(archived...); err != nil {
			e.state.Sessions, e.sessionDirty = previous, dirty
			log.Printf("auto-archive inactive conversations: %v", err)
			return
		}
		e.publishLocked(contracts.Event{Kind: contracts.EventSessionsAutoArchived})
	}
	if len(purge) > 0 {
		if err := e.deleteConversationsLocked(purge, now); err != nil {
			log.Printf("purge archived conversations: %v", err)
		}
	}
}

func (e *Engine) autoArchiveProtectedLocked() map[string]bool {
	parents := make(map[string]string)
	protected := make(map[string]bool)
	for _, session := range e.state.Sessions {
		parents[session.ID] = session.ParentSessionID
	}
	protect := func(id string) {
		for id != "" && !protected[id] {
			protected[id] = true
			id = parents[id]
		}
	}
	for _, session := range e.state.Sessions {
		goal := session.Goal
		if session.Pinned || session.Unread || e.sessionRefs[session.ID] > 0 || e.runs[session.ID] != nil || e.naming[session.ID] != nil ||
			session.Status == contracts.Working || session.Status == contracts.AwaitingInput || session.RunningSubagents > 0 ||
			goal != nil && goal.Status == contracts.GoalActive {
			protect(session.ID)
		}
	}
	for _, queued := range e.state.Queue {
		protect(queued.SessionID)
	}
	for _, terminal := range e.state.Terminals {
		if e.terminals[terminal.ID] != nil {
			protect(terminal.SessionID)
		}
	}
	for id, owner := range e.sessionTools {
		if owner == nil || owner.tasks == nil {
			continue
		}
		for _, task := range owner.tasks.List() {
			if task.FinishedAt.IsZero() {
				protect(id)
				break
			}
		}
	}
	return protected
}
