package engine

import (
	"context"
	"gcode/internal/applog"
	sessionstore "gcode/internal/session/store"
	"time"
)

// persistLocked requires mu on entry and returns with it still held. The
// transaction gate remains held throughout preparation, I/O and installation,
// preserving commit order and the caller's rollback boundary. Transactional
// snapshots wait for the caller to finish, including post-save settlement.
func (e *Engine) persistLocked(required ...string) error {
	return e.persistStateLocked(required, false)
}

// persistProgressLocked saves nonterminal execution progress. Unlike a command
// or final settlement, this state is already safe to display before durability.
func (e *Engine) persistProgressLocked(required ...string) error {
	return e.persistStateLocked(required, true)
}

func (e *Engine) persistStateLocked(required []string, readLive bool) error {
	writer := e.preparePersistenceLocked(required, readLive)
	err := e.withStateUnlocked(readLive, func() error { return writer.Commit(required...) })
	e.journal.Install(writer, err)
	return err
}

func (e *Engine) preparePersistenceLocked(required []string, live bool) *sessionstore.Repository {
	e.journal.MarkDirty(required...)
	e.refreshStatisticsLocked()
	return e.journal.Prepare(live, !live && (len(e.runs) == 0 || e.closed))
}

// withStateUnlocked keeps the transaction gate while running I/O. Live reads
// are allowed only when no uncommitted state has been installed by the caller.
func (e *Engine) withStateUnlocked(readLive bool, commit func() error) error {
	e.persistLiveRead = readLive
	e.mu.view.Unlock()
	defer func() {
		e.mu.view.Lock()
		e.persistLiveRead = false
	}()
	return commit()
}

// Flush independently of model/tool output: a quiet tool must not leave the
// preceding tool results pending until the next message arrives.
func (e *Engine) flushRunningConversations(ctx context.Context) {
	defer close(e.flushDone)
	ticker := time.NewTicker(messagePersistInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			e.mu.Lock()
			if !e.closed {
				var dirty []string
				for id := range e.runs {
					if _, pending := e.journal.Dirty[id]; pending {
						dirty = append(dirty, id)
					}
				}
				if len(dirty) > 0 {
					if err := e.persistProgressLocked(dirty...); err != nil {
						applog.Printf(applog.Storage, "", "flush running conversations: %v", err)
					}
				}
			}
			e.mu.Unlock()
		}
	}
}
