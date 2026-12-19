package engine

import (
	"context"
	"slices"

	"gcode/internal/accounting"
	"gcode/internal/contracts"
)

func (e *Engine) ReadConversationMetrics(ctx context.Context, sessionIDs ...string) (contracts.ConversationMetricsSnapshot, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return contracts.ConversationMetricsSnapshot{}, err
	}
	snapshot := contracts.ConversationMetricsSnapshot{
		Revision: e.state.Revision,
		Metrics:  make(map[string]contracts.ConversationMetrics, len(sessionIDs)),
	}
	for _, id := range sessionIDs {
		if metrics, ok := e.state.Metrics[id]; ok {
			snapshot.Metrics[id] = metrics.Clone()
		}
	}
	return snapshot, nil
}

// refreshStatisticsLocked is the single publication preparation for changed
// execution records, including parents changed while a child is finishing.
func (e *Engine) refreshStatisticsLocked() {
	dirty := make([]string, 0, len(e.journal.Dirty))
	for id := range e.journal.Dirty {
		dirty = append(dirty, id)
	}
	e.refreshMetricsLocked()
	changed := e.refreshApplicationUsageLocked(dirty)
	if changed || len(dirty) > 0 {
		// The statistics file is written only by full commits outside an
		// active turn; mark the projection dirty so the next eligible
		// commit persists it once.
		e.journal.StatisticsDirty = true
	}
}

// Summaries and their source records commit through the same index transaction.
// Merely taking a snapshot or opening a history does not rebuild summaries.
func (e *Engine) refreshMetricsLocked() {
	dirty := make([]string, 0, len(e.journal.Dirty))
	for id := range e.journal.Dirty {
		dirty = append(dirty, id)
	}
	if len(dirty) > 0 {
		accounting.Refresh(&e.state, dirty)
	} else {
		// Persists without conversation changes only prune summaries of
		// removed conversations; skip rebuilding the per-session request and
		// run indexes on every quiet save.
		for id := range e.state.Metrics {
			if e.state.SessionIndex(id) < 0 {
				delete(e.state.Metrics, id)
			}
		}
	}
	for i := range e.state.Runs {
		run := &e.state.Runs[i]
		metrics, exists := e.state.Metrics[run.SessionID]
		if !exists {
			continue
		}
		if turn, exists := metrics.OwnTurns[run.ID]; exists {
			run.Summary = turn.Activity
		}
	}
	// Message time is execution-owned metadata, not a render-time scan of Runs.
	for _, id := range dirty {
		messages, loaded := e.state.Messages[id]
		if !loaded {
			continue
		}
		times := make(map[string]int64)
		for _, run := range e.state.Runs {
			if run.SessionID == id && run.Status != "running" {
				times[run.ID] = run.DurationMS
			}
		}
		copied := false
		for i := range messages {
			ms, exists := times[messages[i].TurnID]
			if !exists || messages[i].DurationMS == ms {
				continue
			}
			if !copied {
				messages = slices.Clone(messages)
				e.state.Messages[id] = messages
				copied = true
			}
			messages[i].DurationMS = ms
		}
	}
}
