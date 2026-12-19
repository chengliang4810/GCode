package store

import (
	"gcode/internal/accounting"
	"gcode/internal/appusage"
	"gcode/internal/contracts"
	"slices"
	"time"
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
	accounting.Refresh(state, ids)
	return true
}

// RestoreUnavailableUsage restores compact records for sessions whose storage
// write could not commit. The durable index must continue to describe the
// previous record for those sessions while retaining newly committed data from
// other sessions.
func RestoreUnavailableUsage(
	current, committed *contracts.ApplicationUsage,
	unavailable []string,
) *contracts.ApplicationUsage {
	if current == nil && committed == nil {
		return nil
	}
	base := committed
	if current != nil {
		copy := current.Clone()
		base = &copy
	} else {
		copy := committed.Clone()
		base = &copy
	}
	if base.Records == nil {
		base.Records = make(map[string][]contracts.UsageRecord)
	}
	ids := make(map[string]struct{}, len(unavailable))
	for _, sessionID := range unavailable {
		if sessionID != "" {
			ids[sessionID] = struct{}{}
		}
	}
	if len(ids) == 0 {
		return base
	}
	for sessionID := range ids {
		delete(base.Records, sessionID)
		if committed == nil {
			continue
		}
		if records, ok := committed.Records[sessionID]; ok {
			base.Records[sessionID] = slices.Clone(records)
		}
	}
	keptRuns := make([]contracts.Run, 0, len(base.Runs))
	for _, run := range base.Runs {
		if _, unavailable := ids[run.SessionID]; !unavailable {
			keptRuns = append(keptRuns, run)
		}
	}
	if committed != nil {
		for _, run := range committed.Runs {
			if _, unavailable := ids[run.SessionID]; unavailable {
				keptRuns = append(keptRuns, run)
			}
		}
	}
	base.Runs = keptRuns
	if base.GeneratedAt.IsZero() {
		base.GeneratedAt = time.Now()
	}
	base.Report = appusage.ToContractReport(appusage.BuildRecords(base.Records, base.Runs, base.GeneratedAt))
	return base
}
