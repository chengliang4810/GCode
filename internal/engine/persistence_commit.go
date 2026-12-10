package engine

import (
	"errors"
	"maps"
	"slices"

	"gcode/internal/storage"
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
		teamCheckpoints: e.teamCheckpoints,
		history:         e.history, context: e.context, contextMemories: e.contextMemories,
		prompts: e.prompts, loadedSessions: e.loadedSessions,
		sessionRecords: e.sessionRecords, sessionHashes: e.sessionHashes, sessionImages: e.sessionImages, imageGarbage: e.imageGarbage,
		goalSchedules: e.goalSchedules, goalCheckpoints: e.goalCheckpoints,
		toolOutputRefs: e.toolOutputRefs, pendingSessionCleanup: e.pendingSessionCleanup,
		sessionDirty: maps.Clone(e.sessionDirty),
		indexHash:    e.indexHash, indexHashKnown: e.indexHashKnown,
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
		e.sessionRecords, e.sessionHashes = writer.sessionRecords, writer.sessionHashes
		e.goalSchedules = writer.goalSchedules
		e.toolOutputRefs = writer.toolOutputRefs
		e.sessionImages = writer.sessionImages
		e.imageGarbage = writer.imageGarbage
		e.sessionDirty = writer.sessionDirty
		e.indexHash, e.indexHashKnown = writer.indexHash, writer.indexHashKnown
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
