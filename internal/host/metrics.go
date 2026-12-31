package host

import (
	"context"

	"gcode/internal/accounting"
	"gcode/internal/contracts"
)

func (e *Host) ReadConversationMetrics(ctx context.Context, sessionIDs ...string) (contracts.ConversationMetricsSnapshot, error) {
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
			metrics.Sources = e.state.ContextUsage[id].Sources
			snapshot.Metrics[id] = metrics.Clone()
		}
	}
	return snapshot, nil
}

// refreshStatisticsLocked is the single publication preparation for changed
// execution records, including parents changed while a child is finishing.
func (e *Host) refreshStatisticsLocked() {
	dirty := make([]string, 0, len(e.journal.Dirty))
	for id := range e.journal.Dirty {
		dirty = append(dirty, id)
	}
	accounting.Prepare(&e.state, e.journal.Attempts, dirty)
	changed := e.journal.Usage.Refresh(&e.state, e.journal.Attempts, e.journal.Transcripts.Loaded, dirty)
	if changed || len(dirty) > 0 {
		// The statistics file is written only by full commits outside an
		// active turn; mark the projection dirty so the next eligible
		// commit persists it once.
		e.journal.StatisticsDirty = true
	}
}
