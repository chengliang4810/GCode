package appusage

import (
	"slices"
	"time"

	"gcode/internal/contracts"
)

type Ledger struct {
	source *contracts.ApplicationUsage
	totals *Aggregator
}

func (l *Ledger) Due(usage *contracts.ApplicationUsage, now time.Time) bool {
	return usage != nil && (Date(usage.GeneratedAt) != Date(now) || usage.GeneratedAt.Location() != now.Location() ||
		usage == l.source && l.totals.NeedsTimeRefresh(now))
}

func (l *Ledger) Refresh(state *contracts.Snapshot, loaded func(string) bool, dirty []string, now time.Time) bool {
	valid := make(map[string]bool, len(state.Sessions))
	for _, s := range state.Sessions {
		valid[s.ID] = true
	}
	active := make(map[string]bool, len(dirty))
	for _, id := range dirty {
		if valid[id] && loaded(id) {
			active[id] = true
		}
	}
	usage := state.ApplicationUsage
	if usage == nil {
		if len(active) == 0 {
			return false
		}
		usage = &contracts.ApplicationUsage{}
		state.ApplicationUsage = usage
	}
	if usage.Records == nil {
		usage.Records = make(map[string][]contracts.UsageRecord)
	}

	// A failed save restores an earlier source, invalidating incremental totals.
	changed := l.source != usage
	if changed {
		l.source = usage
		l.totals = NewAggregator(usage.Records, usage.Runs, now)
	}
	for id := range usage.Records {
		if valid[id] {
			continue
		}
		delete(usage.Records, id)
		l.totals.ReplaceSession(id, nil)
		changed = true
	}
	for id := range active {
		records := contracts.UsageRecordsFromMessages(state.Messages[id])
		if old, found := usage.Records[id]; found && slices.Equal(old, records) {
			continue
		}
		usage.Records[id] = records
		l.totals.ReplaceSession(id, records)
		changed = true
	}
	if runs, updated := updateRuns(usage.Runs, state.Runs, valid, active); updated {
		usage.Runs = runs
		l.totals.SetRuns(runs)
		changed = true
	}
	if !changed && !usage.GeneratedAt.IsZero() && !l.Due(usage, now) {
		return false
	}
	usage.Report = ToContractReport(l.totals.Report(now))
	usage.GeneratedAt = now
	return true
}

func usageRun(run contracts.Run) contracts.Run {
	return contracts.Run{ID: run.ID, SessionID: run.SessionID, Status: run.Status, DurationMS: run.DurationMS}
}

func updateRuns(saved, current []contracts.Run, valid, active map[string]bool) ([]contracts.Run, bool) {
	next := make(map[string][]contracts.Run, len(active))
	for _, r := range current {
		if active[r.SessionID] {
			next[r.SessionID] = append(next[r.SessionID], usageRun(r))
		}
	}
	at := make(map[string]int, len(next))
	changed := false
	for _, r := range saved {
		id := r.SessionID
		if !valid[id] {
			changed = true
			break
		}
		if !active[id] {
			continue
		}
		if at[id] >= len(next[id]) || next[id][at[id]] != r {
			changed = true
			break
		}
		at[id]++
	}
	if !changed {
		for id, runs := range next {
			if at[id] != len(runs) {
				changed = true
				break
			}
		}
	}
	if !changed {
		return saved, false
	}
	out := make([]contracts.Run, 0, len(saved))
	for _, r := range saved {
		id := r.SessionID
		if !valid[id] {
			continue
		}
		if !active[id] {
			out = append(out, r)
			continue
		}
		out = append(out, next[id]...)
		delete(next, id)
	}
	for _, r := range current {
		if rows, ok := next[r.SessionID]; ok {
			out = append(out, rows...)
			delete(next, r.SessionID)
		}
	}
	return out, true
}
