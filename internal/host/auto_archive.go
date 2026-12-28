package host

import (
	"log"
	"maps"
	"slices"
	"time"

	"gcode/internal/contracts"
)

const autoArchiveInterval = 5 * time.Minute

func (e *Host) runAutoArchive() {
	e.scanAutoArchive(time.Now())
	ticker := time.NewTicker(autoArchiveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-e.background.Done():
			return
		case now := <-ticker.C:
			e.scanAutoArchive(now)
		}
	}
}

func (e *Host) scanAutoArchive(now time.Time) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	settings := e.state.Settings.General
	if settings.AutoArchiveAfter != "" || settings.AutoDeleteAfter != "" {
		e.retireSessionsLocked(now)
		e.evictIdleSessionsLocked()
	}
	if settings.WorktreeCleanupAfter == "" {
		e.mu.Unlock()
		return
	}
	expired := e.worktreesLocked().Expired(now)
	e.mu.Unlock()
	for _, candidate := range expired {
		select {
		case <-e.background.Done():
			return
		default:
		}
		if err := e.removeWorktree(e.background, candidate); err != nil {
			log.Printf("retained worktree %s: %v", candidate.Request.WorktreeID, err)
		}
	}
}

func (e *Host) retireSessionsLocked(now time.Time) {
	plan, err := e.library.Retention(now, e.activeSessionsLocked())
	if err != nil {
		log.Print(err)
	}
	if len(plan.Archive) > 0 {
		dirty := maps.Clone(e.journal.Dirty)
		previous := slices.Clone(e.state.Sessions)
		for _, id := range plan.Archive {
			e.state.Sessions[e.state.SessionIndex(id)].SetArchived(true, now)
		}
		if err := e.persistLocked(plan.Archive...); err != nil {
			e.state.Sessions, e.journal.Dirty = previous, dirty
			log.Printf("auto-archive inactive conversations: %v", err)
			return
		}
		for _, id := range plan.Archive {
			e.releaseBrowserLocked(id)
		}
		e.publishLocked(contracts.Event{Kind: contracts.EventSessionsAutoArchived})
	}
	if len(plan.Delete) > 0 {
		if err := e.deleteConversationsLocked(plan.Delete, now); err != nil {
			log.Printf("purge archived conversations: %v", err)
		}
	}
}

func (e *Host) activeSessionsLocked() map[string]bool {
	active := make(map[string]bool)
	for id, refs := range e.sessionRefs {
		if refs > 0 {
			active[id] = true
		}
	}
	for id := range e.runs {
		active[id] = true
	}
	for id := range e.naming {
		active[id] = true
	}
	for _, terminal := range e.state.Terminals {
		if e.terminals[terminal.ID] != nil {
			active[terminal.SessionID] = true
		}
	}
	for id, owner := range e.sessionTools {
		if owner == nil || owner.tasks == nil {
			continue
		}
		for _, task := range owner.tasks.List() {
			if task.FinishedAt.IsZero() {
				active[id] = true
				break
			}
		}
	}
	return active
}
