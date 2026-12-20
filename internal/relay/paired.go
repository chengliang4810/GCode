package relay

import (
	"context"
	"sync"
	"time"

	"gcode/internal/hostauth"
)

// Each live host connection owns its authorization snapshot. A relay restart
// reconstructs it from the host proof rather than a staged device file.
type grantRegistry struct {
	mu           sync.Mutex
	grants       map[string]struct{}
	changed      chan struct{}
	pairingUntil time.Time
}

func (r *grantRegistry) replace(grants []hostauth.RelayGrant) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.grants = make(map[string]struct{}, len(grants))
	for _, grant := range grants {
		r.grants[grant.TokenHash] = struct{}{}
	}
	if r.changed != nil {
		close(r.changed)
	}
	r.changed = make(chan struct{})
}

func (r *grantRegistry) has(hash string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.grants[hash]
	return ok
}

func (r *grantRegistry) notePairing() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pairingUntil = time.Now().Add(time.Minute)
}

// A new token may reach the relay on another socket before its grant update
// is read. Wait only after a pairing attempt and stop when the client cancels.
func (r *grantRegistry) allows(ctx context.Context, hash string) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	for {
		r.mu.Lock()
		_, ok := r.grants[hash]
		wait := time.Now().Before(r.pairingUntil)
		changed := r.changed
		r.mu.Unlock()
		if ok || !wait {
			return ok
		}
		select {
		case <-ctx.Done():
			return false
		case <-changed:
		}
	}
}
