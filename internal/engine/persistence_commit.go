package engine

import (
	"context"
	"errors"
	"gcode/internal/applog"
	"gcode/internal/storage"
	"maps"
	"slices"
	"time"
)

// persistLocked requires mu on entry and returns with it still held. The
// transaction gate remains held throughout preparation, I/O and installation,
// preserving commit order and the caller's rollback boundary. Transactional
// snapshots wait for the caller to finish, including post-save settlement.
func (e *Engine) persistLocked(required ...string) error {
	return e.persistWithWriterLocked(required, false, (*Engine).commitPersistence)
}

// persistProgressLocked saves nonterminal execution progress. Unlike a command
// or final settlement, this state is already safe to display before durability.
func (e *Engine) persistProgressLocked(required ...string) error {
	return e.persistWithWriterLocked(required, true, (*Engine).commitPersistence)
}

// The writer argument is the persistence I/O boundary, allowing tests to hold
// or fail a commit without sleeping or modifying the user's filesystem.
func (e *Engine) persistWithWriterLocked(required []string, readLive bool, commit func(*Engine, ...string) error) error {
	e.markSessionDirtyLocked(required...)
	e.refreshStatisticsLocked()

	// Record bodies, settings and providers stay immutable behind transaction.
	// The writer owns the only slices/maps it changes, so encoding does not
	// need a second deep copy of messages, images or execution history.
	state := e.state
	state.Sessions = slices.Clone(state.Sessions)
	state.Terminals = slices.Clone(state.Terminals)
	writer := &Engine{
		storage: e.storage, state: state, providers: e.providers,
		history: e.history, context: e.context,
		prompts: e.prompts, loadedSessions: e.loadedSessions,
		sessionRecords: e.sessionRecords, sessionImages: e.sessionImages, imageGarbage: e.imageGarbage,
		goalSchedules: e.goalSchedules, goalCheckpoints: e.goalCheckpoints,
		toolOutputRefs: e.toolOutputRefs, pendingSessionCleanup: e.pendingSessionCleanup,
		sessionDirty: maps.Clone(e.sessionDirty),
		indexHash:    e.indexHash, indexHashKnown: e.indexHashKnown,
		statisticsDirty: e.statisticsDirty,
		statisticsWrite: !readLive && (len(e.runs) == 0 || e.closed),
	}
	writer.performance.terminalOutputs = e.performance.terminalOutputs
	writer.performance.encoding = e.performance.encoding

	err := e.withStateUnlocked(readLive, func() error { return commit(writer, required...) })
	e.performance.terminalOutputs = writer.performance.terminalOutputs
	e.performance.encoding = writer.performance.encoding
	for id := range e.performance.terminalOutputs {
		found := false
		for _, item := range e.state.Terminals {
			if item.ID == id {
				found = true
				break
			}
		}
		if !found {
			delete(e.performance.terminalOutputs, id)
		}
	}
	e.persistErrors = writer.persistErrors
	for i := range e.state.Sessions {
		e.state.Sessions[i].StorageError = writer.state.Sessions[i].StorageError
	}
	// Terminal recovery/error state is useful even if the final index failed;
	// output references only change after the writer commits the index.
	e.state.Terminals = writer.state.Terminals
	if err == nil {
		e.sessionRecords = writer.sessionRecords
		e.goalSchedules = writer.goalSchedules
		e.toolOutputRefs = writer.toolOutputRefs
		e.sessionImages = writer.sessionImages
		e.imageGarbage = writer.imageGarbage
		e.sessionDirty = writer.sessionDirty
		e.indexHash, e.indexHashKnown = writer.indexHash, writer.indexHashKnown
		e.statisticsDirty = writer.statisticsDirty
	} else if errors.Is(err, storage.ErrReplacementNotSynced) {
		e.indexHashKnown = false
	}
	return err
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
					if _, pending := e.sessionDirty[id]; pending {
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
