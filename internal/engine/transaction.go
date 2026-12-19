package engine

import (
	"context"
	"errors"
	"maps"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

type mutationScope struct {
	sessionID string
	queueID   string
	checkout  *checkoutResult
	providers bool
}

type mutation struct {
	engine           *Engine
	before           contracts.Snapshot
	providers        []model.Provider
	providersChanged bool
	delta            patchEntryDelta
	required         []string
	afterCommit      func()
	afterUnlock      []func()
}

func (e *Engine) mutate(ctx context.Context, scope mutationScope, apply func(*mutation) error) (resultErr error) {
	e.mu.Lock()
	tx := &mutation{engine: e, providersChanged: scope.providers}
	defer func() {
		// Joined workers may call back into the Engine.
		e.evictIdleSessionsLocked()
		e.mu.Unlock()
		for _, cleanup := range tx.afterUnlock {
			cleanup()
		}
	}()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}

	checkout := scope.checkout
	if checkout != nil {
		found := false
		for _, project := range e.state.Projects {
			if project.ID == checkout.projectID && project.Path == checkout.projectPath {
				found = true
			}
		}
		if !found {
			return errors.New("the project changed while preparing the checkout")
		}
	}

	affectedSession := scope.sessionID
	if affectedSession == "" && scope.queueID != "" {
		if i := e.queuedIndexLocked(scope.queueID, ""); i >= 0 {
			affectedSession = e.state.Queue[i].SessionID
		}
	}
	tx.required = []string{affectedSession}
	// Load before taking the transaction snapshot. Failed validation must not
	// leave a loaded flag paired with rolled-back, empty execution history.
	if affectedSession != "" {
		if err := e.ensureSessionDataLocked(affectedSession); err != nil {
			e.publishLocked(contracts.Event{Kind: "storage.unavailable", SessionID: affectedSession})
			return err
		}
	}
	tx.before = contracts.CloneSnapshot(e.state)
	providers := e.providers
	if scope.providers {
		providers = slices.Clone(e.providers)
	}
	tx.providers = providers
	taskModels := maps.Clone(e.taskModels)
	history, executionContext := maps.Clone(e.history), maps.Clone(e.context)
	records, loaded := maps.Clone(e.sessionRecords), maps.Clone(e.loadedSessions)
	dirty := maps.Clone(e.sessionDirty)
	defer func() {
		if resultErr != nil {
			for _, session := range e.state.Sessions {
				if !loaded[session.ID] && e.loadedSessions[session.ID] && !slices.ContainsFunc(tx.before.Sessions, func(previous contracts.Session) bool { return previous.ID == session.ID }) {
					e.releaseEmptySessionDirectories(session)
				}
			}
			storageErrors := map[string]string{}
			for _, session := range e.state.Sessions {
				if session.StorageError != "" {
					storageErrors[session.ID] = session.StorageError
				}
			}
			e.state, e.providers, e.history, e.context = tx.before, providers, history, executionContext
			e.taskModels = taskModels
			e.sessionRecords, e.loadedSessions = records, loaded
			e.sessionDirty = dirty
			for i := range e.state.Sessions {
				if message := storageErrors[e.state.Sessions[i].ID]; message != "" {
					e.state.Sessions[i].StorageError = message
				}
			}
			if len(storageErrors) > 0 {
				e.publishLocked(contracts.Event{Kind: "storage.unavailable", SessionID: affectedSession})
			}
		}
	}()

	return apply(tx)
}

func (tx *mutation) commit(event contracts.Event) error {
	e := tx.engine
	var persistErr error
	providers := tx.providers
	if tx.before.Settings.Revision != e.state.Settings.Revision || tx.providersChanged {
		persistErr = e.persistProfileLocked(tx.before.Settings, providers, tx.required...)
	} else {
		persistErr = e.persistLocked(tx.required...)
	}
	if persistErr != nil {
		return persistErr
	}
	if tx.afterCommit != nil {
		tx.afterCommit()
	}
	for _, session := range e.state.Sessions {
		if session.Archived {
			if run := e.runs[session.ID]; run != nil {
				run.cancel()
			}
		}
	}
	e.publishWithEntryOpsLocked(event, tx.delta)
	return nil
}
