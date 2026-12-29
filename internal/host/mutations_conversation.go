package host

import (
	"context"
	"errors"
	goals "gcode/internal/session/goal"
	"slices"
	"time"

	"gcode/internal/contracts"
)

func (e *Host) CreateSession(ctx context.Context, command contracts.CreateSession) error {
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		if _, exists := e.library.Creation(command.RequestID); exists {
			return nil
		}
		session, err := e.journal.Create(command, "")
		if err != nil {
			return err
		}
		if session.ProjectID != "" {
			session, err = e.prepareSessionWorkspaceLocked(ctx, session, false)
			if err != nil {
				return err
			}
			e.state.Sessions[e.state.SessionIndex(session.ID)] = session
		}
		return tx.commit(contracts.Event{Kind: contracts.EventSessionCreated, SessionID: session.ID})
	})
}

func (e *Host) UpdateSession(ctx context.Context, command contracts.UpdateSession) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.ID}, func(tx *mutation) error {
		index := e.state.SessionIndex(command.ID)
		if index < 0 {
			return errors.New("session not found")
		}
		session := &e.state.Sessions[index]
		if err := e.library.Edit(session, command); err != nil {
			return err
		}
		if command.ModelID != nil || command.ReasoningLevel != nil {
			if session.ManagedExecution() {
				return errors.New("managed execution settings are read-only")
			}
			if err := e.setSessionModelLocked(session, command.ModelID, command.ReasoningLevel); err != nil {
				return err
			}
		}
		if command.Title != nil {
			tx.afterCommit = func() { e.cancelNamingLocked(command.ID) }
		}
		return tx.commit(contracts.Event{Kind: contracts.EventSessionEdited, SessionID: command.ID})
	})
}

func (e *Host) AcknowledgeSession(ctx context.Context, command contracts.AcknowledgeSession) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		index := e.state.SessionIndex(command.SessionID)
		if index < 0 {
			return errors.New("session not found")
		}
		// The failed status marks a result nobody has read yet. Reading it
		// returns the session to idle; LastOutcome keeps naming the failure for
		// the transcript, the menu bar and the failed turn's edit anchor.
		if e.state.Sessions[index].Status == contracts.Errored {
			e.state.Sessions[index].Status = contracts.Idle
		}
		return tx.commit(contracts.Event{Kind: contracts.EventSessionEdited, SessionID: command.SessionID})
	})
}

func (e *Host) ArchiveSession(ctx context.Context, command contracts.ArchiveSession) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.ID}, func(tx *mutation) error {
		var archivedGoal goals.Scope
		index := e.state.SessionIndex(command.ID)
		if index < 0 {
			return errors.New("session not found")
		}
		e.state.Sessions[index].SetArchived(command.Enabled, time.Now())
		if command.Enabled {
			e.state.Sessions[index].QueuePauseID = ""
			e.state.Queue = slices.DeleteFunc(e.state.Queue, func(q contracts.QueuedMessage) bool { return q.SessionID == command.ID })
			archivedGoal = e.pauseArchivedGoalLocked(&e.state.Sessions[index])
		}
		tx.afterCommit = func() {
			if command.Enabled {
				e.releaseBrowserLocked(command.ID)
			}
			if run := e.runs[command.ID]; command.Enabled && run != nil {
				run.Stop()
			}
			if archivedGoal.ID != "" {
				e.stopGoalWorkLocked(archivedGoal)
			}
		}
		return tx.commit(contracts.Event{Kind: contracts.EventSessionEdited, SessionID: command.ID})
	})
}

func (e *Host) DeleteSession(ctx context.Context, command contracts.DeleteSession) error {
	if err := command.Validate(); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	defer e.evictIdleSessionsLocked()
	return e.deleteSessionLocked(command.ID)
}

func (e *Host) RetrySessionStorage(ctx context.Context, command contracts.RetrySessionStorage) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		tx.afterCommit = func() {
			e.retryPendingSessionCleanupLocked()
		}
		return tx.commit(contracts.Event{Kind: contracts.EventSessionStorageRestored, SessionID: command.SessionID})
	})
}

func (e *Host) ReorderSession(ctx context.Context, command contracts.ReorderSession) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		ids, err := e.library.ReorderSession(command)
		if err != nil {
			return err
		}
		tx.required = ids
		return tx.commit(contracts.Event{Kind: contracts.EventSessionsReordered})
	})
}

func (e *Host) ReorderProjectSession(ctx context.Context, command contracts.ReorderProjectSession) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		ids, err := e.library.ReorderProjectSession(command.Reorder)
		if err != nil {
			return err
		}
		tx.required = ids
		return tx.commit(contracts.Event{Kind: contracts.EventSessionsReordered})
	})
}

func (e *Host) CreateGroup(ctx context.Context, command contracts.CreateGroup) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		if err := e.library.CreateGroup(command); err != nil {
			return err
		}
		return tx.commit(contracts.Event{Kind: contracts.EventSessionGroupsChanged})
	})
}

func (e *Host) RenameGroup(ctx context.Context, command contracts.RenameGroup) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		if err := e.library.RenameGroup(command); err != nil {
			return err
		}
		return tx.commit(contracts.Event{Kind: contracts.EventSessionGroupsChanged})
	})
}

func (e *Host) DeleteGroup(ctx context.Context, command contracts.DeleteGroup) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		ids, err := e.library.DeleteGroup(command)
		if err != nil {
			return err
		}
		tx.required = ids
		return tx.commit(contracts.Event{Kind: contracts.EventSessionGroupsChanged})
	})
}

func (e *Host) ReorderGroup(ctx context.Context, command contracts.ReorderGroup) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		if err := e.library.ReorderGroup(command); err != nil {
			return err
		}
		return tx.commit(contracts.Event{Kind: contracts.EventSessionGroupsChanged})
	})
}
