package engine

import (
	"context"
	"errors"

	"gcode/internal/contracts"
)

// HostStatus reports the counters a probe needs without building a snapshot.
// It only takes the state lock: a busy turn must not turn a health check into a
// timeout, and the facts returned here are cheap to read.
func (e *Engine) HostStatus(context.Context) (contracts.HostStatus, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return contracts.HostStatus{}, errors.New("the engine is closed")
	}
	return contracts.HostStatus{Revision: e.state.Revision, Sequence: e.sequence}, nil
}
