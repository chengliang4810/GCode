package engine

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"time"

	"gcode/internal/appusage"
	"gcode/internal/contracts"
)

var _ contracts.ApplicationUsageService = (*Engine)(nil)

// refreshApplicationUsageLocked updates the compact usage ledger and its
// generated report while Engine.mu is held. Only loaded dirty sessions may
// project resident messages; historical sessions without an existing compact
// record are deliberately left untouched.
func (e *Engine) refreshApplicationUsageLocked(dirty []string) bool {
	return e.refreshApplicationUsageAtLocked(dirty, time.Now())
}

func (e *Engine) refreshApplicationUsageAtLocked(dirty []string, now time.Time) bool {
	usage := e.state.ApplicationUsage
	if usage == nil {
		if !e.hasLoadedDirtyUsageSessionLocked(dirty) {
			return false
		}
		usage = &contracts.ApplicationUsage{}
		e.state.ApplicationUsage = usage
	}
	if usage.Records == nil {
		usage.Records = make(map[string][]contracts.UsageRecord)
	}

	cache := e.performance.applicationUsage
	newSource := cache == nil || cache.source != usage
	if newSource {
		cache = &applicationUsageCache{source: usage, aggregator: appusage.NewAggregator(usage.Records, usage.Runs, now), sessions: make(map[string]struct{}), runs: make(map[string][]applicationUsageRun)}
		for _, run := range usage.Runs {
			cache.runs[run.SessionID] = append(cache.runs[run.SessionID], applicationUsageRun{id: run.ID, status: run.Status, duration: run.DurationMS})
		}
		// Include invalid ledger owners in the first membership diff so loading a
		// snapshot also removes usage belonging to already-deleted conversations.
		for sessionID := range usage.Records {
			cache.sessions[sessionID] = struct{}{}
		}
		for sessionID := range cache.runs {
			cache.sessions[sessionID] = struct{}{}
		}
		e.performance.applicationUsage = cache
	}
	ledgerChanged, runsChanged := false, false
	validSessions := make(map[string]struct{}, len(e.state.Sessions))
	for _, session := range e.state.Sessions {
		validSessions[session.ID] = struct{}{}
	}
	for sessionID := range cache.sessions {
		if _, valid := validSessions[sessionID]; valid {
			continue
		}
		if _, exists := usage.Records[sessionID]; exists {
			delete(usage.Records, sessionID)
			cache.aggregator.ReplaceSession(sessionID, nil)
			ledgerChanged = true
		}
		if len(cache.runs[sessionID]) > 0 {
			usage.Runs, _ = replaceApplicationUsageRuns(usage.Runs, sessionID, nil)
			runsChanged = true
		}
		delete(cache.runs, sessionID)
	}
	cache.sessions = validSessions
	dirtySet := make(map[string]struct{}, len(dirty))
	for _, sessionID := range dirty {
		if sessionID != "" {
			dirtySet[sessionID] = struct{}{}
		}
	}
	for sessionID := range dirtySet {
		if _, valid := validSessions[sessionID]; !valid || !e.transcripts.Loaded(sessionID) {
			continue
		}
		records := contracts.UsageRecordsFromMessages(e.state.Messages[sessionID])
		if old, exists := usage.Records[sessionID]; !exists || !reflect.DeepEqual(old, records) {
			usage.Records[sessionID] = records
			cache.aggregator.ReplaceSession(sessionID, records)
			ledgerChanged = true
		}
		var runs []contracts.Run
		for _, run := range e.state.Runs {
			if run.SessionID == sessionID {
				runs = append(runs, run)
			}
		}
		projected := contracts.UsageRuns(runs)
		if !equalApplicationUsageRuns(cache.runs[sessionID], projected) {
			usage.Runs, _ = replaceApplicationUsageRuns(usage.Runs, sessionID, projected)
			cache.runs[sessionID] = make([]applicationUsageRun, len(projected))
			for i, run := range projected {
				cache.runs[sessionID][i] = applicationUsageRun{id: run.ID, status: run.Status, duration: run.DurationMS}
			}
			runsChanged = true
		}
	}
	if runsChanged {
		cache.aggregator.SetRuns(usage.Runs)
		ledgerChanged = true
	}
	if !newSource && !ledgerChanged && !usage.GeneratedAt.IsZero() && !cache.aggregator.NeedsTimeRefresh(now) {
		return false
	}
	usage.Report = appusage.ToContractReport(cache.aggregator.Report(now))
	usage.GeneratedAt = now
	return true
}

type applicationUsageCache struct {
	source     *contracts.ApplicationUsage
	aggregator *appusage.Aggregator
	sessions   map[string]struct{}
	runs       map[string][]applicationUsageRun
}

type applicationUsageRun struct {
	id, status string
	duration   int64
}

func equalApplicationUsageRuns(cached []applicationUsageRun, current []contracts.Run) bool {
	if len(cached) != len(current) {
		return false
	}
	for i, run := range current {
		if cached[i] != (applicationUsageRun{id: run.ID, status: run.Status, duration: run.DurationMS}) {
			return false
		}
	}
	return true
}

func replaceApplicationUsageRuns(current []contracts.Run, sessionID string, replacement []contracts.Run) ([]contracts.Run, bool) {
	oldCount := 0
	first := -1
	for index, run := range current {
		if run.SessionID == sessionID {
			oldCount++
			if first < 0 {
				first = index
			}
		}
	}
	if oldCount == len(replacement) {
		position := 0
		unchanged := true
		for _, run := range current {
			if run.SessionID != sessionID {
				continue
			}
			if !reflect.DeepEqual(run, replacement[position]) {
				unchanged = false
				break
			}
			position++
		}
		if unchanged {
			return current, false
		}
	}
	without := make([]contracts.Run, 0, len(current)-oldCount+len(replacement))
	for _, run := range current {
		if run.SessionID != sessionID {
			without = append(without, run)
		}
	}
	if first < 0 {
		return append(without, replacement...), true
	}
	if first > len(without) {
		first = len(without)
	}
	updated := make([]contracts.Run, 0, len(without)+len(replacement))
	updated = append(updated, without[:first]...)
	updated = append(updated, replacement...)
	updated = append(updated, without[first:]...)
	return updated, true
}

func (e *Engine) hasLoadedDirtyUsageSessionLocked(dirty []string) bool {
	for _, sessionID := range dirty {
		if sessionID != "" && e.state.SessionIndex(sessionID) >= 0 && e.transcripts.Loaded(sessionID) {
			return true
		}
	}
	return false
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

// ReadApplicationUsage returns the durable report without loading historical
// session records or exposing the compact ledger to the UI.
func (e *Engine) ReadApplicationUsage(ctx context.Context) (contracts.ApplicationUsage, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return contracts.ApplicationUsage{}, err
	}
	if e.state.ApplicationUsage == nil {
		if len(e.state.Sessions) > 0 {
			return contracts.ApplicationUsage{}, errors.New("Saved usage statistics are unavailable for these historical records.")
		}
		return contracts.ApplicationUsage{GeneratedAt: time.Now()}, nil
	}
	now := time.Now()
	cache := e.performance.applicationUsage
	calendarChanged := appusage.Date(e.state.ApplicationUsage.GeneratedAt) != appusage.Date(now) ||
		e.state.ApplicationUsage.GeneratedAt.Location() != now.Location()
	if calendarChanged || cache != nil && cache.source == e.state.ApplicationUsage && cache.aggregator.NeedsTimeRefresh(now) {
		if e.refreshApplicationUsageLocked(nil) {
			e.statisticsDirty = true
		}
		if err := e.persistLocked(); err != nil {
			return contracts.ApplicationUsage{}, err
		}
	}
	usage := e.state.ApplicationUsage
	return contracts.ApplicationUsage{
		Report:      usage.Report.Clone(),
		GeneratedAt: usage.GeneratedAt,
	}, nil
}
