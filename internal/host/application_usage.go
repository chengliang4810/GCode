package host

import (
	"context"
	"errors"
	"time"

	"gcode/internal/contracts"
)

var _ contracts.ApplicationUsageService = (*Host)(nil)

// ReadApplicationUsage returns the durable report without loading historical
// session records or exposing the compact ledger to the UI.
func (e *Host) ReadApplicationUsage(ctx context.Context) (contracts.ApplicationUsage, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return contracts.ApplicationUsage{}, err
	}
	if e.journal.Usage == nil && len(e.state.Sessions) > 0 {
		return contracts.ApplicationUsage{}, errors.New("saved usage statistics unavailable for the existing conversations")
	}
	return e.journal.Usage.Report(time.Now()), nil
}
