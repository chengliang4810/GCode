package engine

import (
	"context"
	"errors"
	"gcode/internal/gitworkspace"
	"maps"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

type mutationScope struct {
	sessionID string
	queueID   string
	checkout  *gitworkspace.Checkout
	providers bool
}

type mutation struct {
	engine           *Engine
	before           contracts.Snapshot
	providers        []model.Provider
	providersChanged bool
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
			if project.ID == checkout.ProjectID && project.Path == checkout.ProjectPath {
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
		if err := e.journal.EnsureLoaded(affectedSession); err != nil {
			e.publishLocked(contracts.Event{Kind: contracts.EventStorageUnavailable, SessionID: affectedSession})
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
	transcripts := e.journal.Transcripts.Checkpoint()
	records := maps.Clone(e.journal.Records)
	dirty := maps.Clone(e.journal.Dirty)
	defer func() {
		if resultErr != nil {
			for _, session := range e.state.Sessions {
				if !transcripts.Loaded(session.ID) && e.journal.Transcripts.Loaded(session.ID) && !slices.ContainsFunc(tx.before.Sessions, func(previous contracts.Session) bool { return previous.ID == session.ID }) {
					e.journal.ReleaseEmpty(session)
				}
			}
			storageErrors := map[string]string{}
			for _, session := range e.state.Sessions {
				if session.StorageError != "" {
					storageErrors[session.ID] = session.StorageError
				}
			}
			e.state, e.providers, e.journal.Transcripts = tx.before, providers, transcripts
			e.taskModels = taskModels
			e.journal.Records = records
			e.journal.Dirty = dirty
			for i := range e.state.Sessions {
				if message := storageErrors[e.state.Sessions[i].ID]; message != "" {
					e.state.Sessions[i].StorageError = message
				}
			}
			if len(storageErrors) > 0 {
				e.publishLocked(contracts.Event{Kind: contracts.EventStorageUnavailable, SessionID: affectedSession})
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
				run.Stop()
			}
		}
	}
	e.publishLocked(event)
	return nil
}
