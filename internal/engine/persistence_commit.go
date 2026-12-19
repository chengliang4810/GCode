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
	return e.persistStateLocked(required, false)
}

// persistProgressLocked saves nonterminal execution progress. Unlike a command
// or final settlement, this state is already safe to display before durability.
func (e *Engine) persistProgressLocked(required ...string) error {
	return e.persistStateLocked(required, true)
}

func (e *Engine) persistStateLocked(required []string, readLive bool) error {
	writer := e.preparePersistenceLocked(required, readLive)
	err := e.withStateUnlocked(readLive, func() error { return writer.commitPersistence(required...) })
	e.installPersistenceLocked(writer, err)
	return err
}

func (e *Engine) preparePersistenceLocked(required []string, readLive bool) *Engine {
	e.markSessionDirtyLocked(required...)
	e.refreshStatisticsLocked()

	// Record bodies stay immutable behind transaction.
	// The writer owns the only slices/maps it changes, so encoding does not
	// need a second deep copy of messages, images or execution history.
	state := e.state
	if readLive {
		state.Messages = maps.Clone(e.state.Messages)
		for id, run := range e.runs {
			messages := state.Messages[id]
			if _, dirty := e.sessionDirty[id]; !dirty || run.reply.Current(messages) == nil {
				continue
			}
			messages = slices.Clone(messages)
			at := run.reply.Index
			messages[at].Blocks = slices.Clone(messages[at].Blocks)
			state.Messages[id] = messages
		}
	}
	state.Sessions = slices.Clone(state.Sessions)
	state.Terminals = slices.Clone(state.Terminals)
	writer := &Engine{
		storage: e.storage, state: state,
		history: e.history, context: e.context,
		prompts: e.prompts, loadedSessions: e.loadedSessions,
		sessionRecords: e.sessionRecords, sessionImages: e.sessionImages, imageGarbage: e.imageGarbage,
		toolOutputRefs: e.toolOutputRefs, pendingSessionCleanup: e.pendingSessionCleanup,
		sessionDirty: e.sessionDirty,
		indexHash:    e.indexHash, indexHashKnown: e.indexHashKnown,
		statisticsDirty: e.statisticsDirty,
		statisticsWrite: !readLive && (len(e.runs) == 0 || e.closed),
	}
	writer.performance.terminalOutputs = e.performance.terminalOutputs
	writer.performance.encoding = e.performance.encoding
	e.sessionDirty = nil
	return writer
}

func (e *Engine) installPersistenceLocked(writer *Engine, err error) {
	e.performance.terminalOutputs = writer.performance.terminalOutputs
	e.performance.encoding = writer.performance.encoding
	if e.performance.encoding != nil {
		clear(e.performance.encoding.forks)
	}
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
	if e.sessionDirty == nil {
		e.sessionDirty = writer.sessionDirty
	} else {
		maps.Copy(e.sessionDirty, writer.sessionDirty)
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
		e.toolOutputRefs = writer.toolOutputRefs
		e.sessionImages = writer.sessionImages
		e.imageGarbage = writer.imageGarbage
		e.indexHash, e.indexHashKnown = writer.indexHash, writer.indexHashKnown
		e.statisticsDirty = writer.statisticsDirty
	} else if errors.Is(err, storage.ErrReplacementNotSynced) {
		e.indexHashKnown = false
	}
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
