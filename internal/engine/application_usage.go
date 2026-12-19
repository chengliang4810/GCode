package engine

import (
	"context"
	"errors"
	"time"

	"gcode/internal/contracts"
)

var _ contracts.ApplicationUsageService = (*Engine)(nil)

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
	if now := time.Now(); e.usage.Due(e.state.ApplicationUsage, now) {
		if e.usage.Refresh(&e.state, e.journal.Transcripts.Loaded, nil, now) {
			e.journal.StatisticsDirty = true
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
