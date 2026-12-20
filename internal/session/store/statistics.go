package store

import (
	"time"

	"gcode/internal/accounting"
	"gcode/internal/contracts"
)

// Freeze open intervals using the last committed execution duration on host
// restart. An ended host cannot leave a saved summary clock ticking forever.
func FreezeRecoveredMetrics(state *contracts.Snapshot) bool {
	changed := false
	for id, metrics := range state.Metrics {
		freeze := func(value contracts.ExecutionMetrics, turn string) contracts.ExecutionMetrics {
			if value.RunningSince.IsZero() {
				return value
			}
			changed = true
			end := value.RunningSince
			for _, run := range state.Runs {
				if run.SessionID == id && (turn == "" || run.ID == turn) && !run.StartedAt.IsZero() {
					candidate := run.StartedAt.Add(time.Duration(run.DurationMS) * time.Millisecond)
					if run.FinishedAt != nil {
						candidate = *run.FinishedAt
					}
					if candidate.After(end) {
						end = candidate
					}
				}
			}
			value.WallDuration += max(0, end.Sub(value.RunningSince))
			value.RunningSince = time.Time{}
			for i := range value.Spans {
				if value.Spans[i].End.IsZero() {
					value.Spans[i].End = end
				}
			}
			return value
		}
		metrics.Own = freeze(metrics.Own, "")
		for turn, value := range metrics.OwnTurns {
			metrics.OwnTurns[turn] = freeze(value, turn)
		}
		state.Metrics[id] = metrics
	}
	if !changed {
		return false
	}
	ids := make([]string, 0, len(state.Sessions))
	for _, session := range state.Sessions {
		ids = append(ids, session.ID)
	}
	accounting.Refresh(state, nil, ids)
	return true
}
