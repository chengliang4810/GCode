package engine

import (
	"log"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"gcode/internal/contracts"
)

const autoArchiveInterval = 5 * time.Minute

func (e *Engine) runAutoArchive() {
	defer e.wg.Done()
	ticker := time.NewTicker(autoArchiveInterval)
	defer ticker.Stop()
	for {
		e.scanAutoArchive(time.Now())
		select {
		case <-e.done:
			return
		case <-ticker.C:
		}
	}
}

func (e *Engine) scanAutoArchive(now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	days, _ := strconv.Atoi(strings.TrimSuffix(e.state.Settings.General.AutoArchiveAfter, "d"))
	switch days {
	case 3, 7, 14, 30:
	default:
		return
	}
	defer e.evictIdleSessionsLocked()
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour)
	eligible := func(session contracts.Session) bool {
		return session.DeviceID == "local" && session.TopLevel() && !session.Archived && !session.Pinned && !session.Unread &&
			!session.UpdatedAt.IsZero() && !session.UpdatedAt.After(cutoff)
	}
	protected := e.autoArchiveProtectedLocked()
	var candidates []int
	for i, session := range e.state.Sessions {
		if !eligible(session) || protected[session.ID] {
			continue
		}
		if err := e.ensureSessionDataLocked(session.ID); err != nil {
			log.Printf("auto-archive conversation %s: %v", session.ID, err)
			continue
		}
		candidates = append(candidates, i)
	}
	if len(candidates) == 0 {
		return
	}
	// Loading a cold record can recover a queued message or an active goal.
	protected = e.autoArchiveProtectedLocked()
	dirty := maps.Clone(e.sessionDirty)
	var changed []string
	for _, index := range candidates {
		session := &e.state.Sessions[index]
		if eligible(*session) && !protected[session.ID] {
			session.Archived = true
			changed = append(changed, session.ID)
		}
	}
	if len(changed) == 0 {
		return
	}
	if err := e.persistLocked(changed...); err != nil {
		for _, index := range candidates {
			if slices.Contains(changed, e.state.Sessions[index].ID) {
				e.state.Sessions[index].Archived = false
			}
		}
		e.sessionDirty = dirty
		log.Printf("auto-archive inactive conversations: %v", err)
		return
	}
	e.publishLocked(contracts.Event{Kind: "sessions.auto-archived"})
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
		if e.sessionRefs[session.ID] > 0 || e.runs[session.ID] != nil || e.naming[session.ID] != nil ||
			session.Status == contracts.Working || session.Status == contracts.AwaitingInput || session.RunningSubagents > 0 ||
			goal != nil && (goal.Status == contracts.GoalActive || goal.Status == contracts.GoalVerifying || goal.Status == contracts.GoalResumePending) {
			protect(session.ID)
		}
	}
	for _, queued := range e.state.Queue {
		protect(queued.SessionID)
	}
	for _, team := range e.state.TeamRuns {
		if team.Status == "active" || team.Status == "paused" {
			protect(team.SessionID)
		}
	}
	for _, workflow := range e.state.WorkflowRuns {
		if workflow.Status == contracts.WorkflowStatusPending || workflow.Status == contracts.WorkflowStatusRunning {
			protect(workflow.SessionID)
		}
	}
	for _, terminal := range e.state.Terminals {
		if e.terminals[terminal.ID] != nil {
			protect(terminal.SessionID)
		}
	}
	for id, owner := range e.sessionTools {
		for _, task := range owner.tasks.List() {
			if task.FinishedAt.IsZero() {
				protect(id)
				break
			}
		}
	}
	return protected
}
