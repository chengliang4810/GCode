package session

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"gcode/internal/contracts"
)

func ConversationOwners(sessions []contracts.Session, roots []string) map[string]string {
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

type RetentionPlan struct {
	Archive []string
	Delete  []string
}

func (l Library) Retention(now time.Time, busy map[string]bool) (RetentionPlan, error) {
	settings := l.state.Settings.General
	eligible := func(s contracts.Session) bool {
		if s.DeviceID != "local" || !s.TopLevel() || s.Pinned || s.Unread || busy[s.ID] {
			return false
		}
		if s.Archived {
			return contracts.RetentionDue(now, s.ArchivedAt, settings.AutoDeleteAfter)
		}
		return contracts.RetentionDue(now, s.UpdatedAt, settings.AutoArchiveAfter)
	}
	var plan RetentionPlan
	var roots []string
	for _, s := range l.state.Sessions {
		if eligible(s) {
			roots = append(roots, s.ID)
		}
	}
	if len(roots) == 0 {
		return plan, nil
	}
	owners := ConversationOwners(l.state.Sessions, roots)
	var problems error
	protected := make(map[string]bool)
	for id, root := range owners {
		if protected[root] {
			continue
		}
		if busy[id] {
			protected[root] = true
			continue
		}
		if err := l.journal.EnsureLoaded(id); err != nil {
			problems = errors.Join(problems, fmt.Errorf("retain unavailable conversation %s: %w", id, err))
			protected[root] = true
		}
	}
	for _, row := range l.state.Queue {
		if owner := owners[row.SessionID]; owner != "" {
			protected[owner] = true
		}
	}
	recent := make(map[string]bool)
	for _, s := range l.state.Sessions {
		root := owners[s.ID]
		if root == "" || protected[root] {
			continue
		}
		if s.Pinned || s.Unread || s.WaitingForStorage || s.Status == contracts.Working || s.Status == contracts.AwaitingInput || s.RunningSubagents > 0 || s.Goal != nil && s.Goal.Status == contracts.GoalActive {
			protected[root] = true
		}
		if root != s.ID && !contracts.RetentionDue(now, s.UpdatedAt, settings.AutoArchiveAfter) {
			recent[root] = true
		}
	}
	for _, s := range l.state.Sessions {
		if owners[s.ID] != s.ID || protected[s.ID] || !eligible(s) {
			continue
		}
		if s.Archived {
			plan.Delete = append(plan.Delete, s.ID)
		} else if !recent[s.ID] {
			plan.Archive = append(plan.Archive, s.ID)
		}
	}
	return plan, problems
}
