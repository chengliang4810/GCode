package store

import (
	"time"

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
			return value
		}
		metrics.Summary = freeze(metrics.Summary, "")
		for turn, value := range metrics.Turns {
			metrics.Turns[turn] = freeze(value, turn)
		}
		state.Metrics[id] = metrics
	}
	return changed
}
