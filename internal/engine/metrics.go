package engine

import (
	"context"
	"time"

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
	accounting.Prepare(&e.state, dirty)
	changed := e.usage.Refresh(&e.state, e.journal.Transcripts.Loaded, dirty, time.Now())
	if changed || len(dirty) > 0 {
		// The statistics file is written only by full commits outside an
		// active turn; mark the projection dirty so the next eligible
		// commit persists it once.
		e.journal.StatisticsDirty = true
	}
}
