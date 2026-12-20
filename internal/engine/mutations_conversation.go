package engine

import (
	"context"
	"errors"
	"gcode/internal/gitworkspace"
	sessions "gcode/internal/session"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

func (e *Engine) CreateSession(ctx context.Context, command contracts.CreateSession) error {
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		for _, session := range e.state.Sessions {
			if command.RequestID != "" && session.CreationRequestID == command.RequestID {
				return nil
			}
		}
		session, err := e.newSessionLocked(command.ProjectID, command.Name, "")
		if err != nil {
			return err
		}

		e.state.Sessions[e.state.SessionIndex(session.ID)].CreationRequestID = command.RequestID
		return tx.commit(contracts.Event{Kind: contracts.EventSessionCreated, SessionID: session.ID})
	})
}

func (e *Engine) ForkSession(ctx context.Context, command contracts.ForkSession) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	if command.Checkout != nil {
		return e.branchCheckout(ctx, command)
	}
	return e.forkSession(ctx, command, nil)
}

func (e *Engine) forkSession(ctx context.Context, command contracts.ForkSession, checkout *gitworkspace.Checkout) error {
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID, checkout: checkout}, func(tx *mutation) error {
		parentID := command.SessionID
		index := e.state.SessionIndex(parentID)
		if index < 0 {
			return errors.New("parent session not found")
		}
		for _, session := range e.state.Sessions {
			if command.RequestID != "" && session.CreationRequestID == command.RequestID {
				return nil
			}
		}
		parent := e.state.Sessions[index]
		side := command.Action == contracts.ForkSideChat
		if _, err := e.newForkLocked(parent, command.RequestID, command.Name, side, checkout, ""); err != nil {
			return err
		}
		if checkout != nil {
			tx.afterCommit = func() { checkout.Accepted = true }
		}
		if side {
			return tx.commit(contracts.Event{Kind: contracts.EventSessionForked})
		}
		return tx.commit(contracts.Event{Kind: contracts.EventStateChanged})
	})
}

func (e *Engine) UpdateSession(ctx context.Context, command contracts.UpdateSession) error {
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

func (e *Engine) AcknowledgeSession(ctx context.Context, command contracts.AcknowledgeSession) error {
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

func (e *Engine) ArchiveSession(ctx context.Context, command contracts.ArchiveSession) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.ID}, func(tx *mutation) error {
		var archivedGoal goalScope
		index := e.state.SessionIndex(command.ID)
		if index < 0 {
			return errors.New("session not found")
		}
		e.state.Sessions[index].SetArchived(command.Enabled, time.Now())
		if command.Enabled {
			e.state.Queue = slices.DeleteFunc(e.state.Queue, func(q contracts.QueuedMessage) bool { return q.SessionID == command.ID })
			archivedGoal = e.pauseArchivedGoalLocked(&e.state.Sessions[index])
		}
		tx.afterCommit = func() {
			if run := e.runs[command.ID]; command.Enabled && run != nil {
				run.Stop()
			}
			if archivedGoal.id != "" {
				e.stopGoalWorkLocked(archivedGoal)
			}
		}
		return tx.commit(contracts.Event{Kind: contracts.EventSessionEdited, SessionID: command.ID})
	})
}

func (e *Engine) DeleteSession(ctx context.Context, command contracts.DeleteSession) error {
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

func (e *Engine) RetrySessionStorage(ctx context.Context, command contracts.RetrySessionStorage) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		if err := e.journal.EnsureLoaded(command.SessionID); err != nil {
			return err
		}
		tx.afterCommit = func() {
			e.retryPendingSessionCleanupLocked()
		}
		return tx.commit(contracts.Event{Kind: contracts.EventStateChanged})
	})
}

func (e *Engine) ReorderSession(ctx context.Context, command contracts.ReorderSession) error {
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
		return tx.commit(contracts.Event{Kind: contracts.EventSessionEdited})
	})
}

func (e *Engine) ReorderProjectSession(ctx context.Context, command contracts.ReorderProjectSession) error {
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
		return tx.commit(contracts.Event{Kind: contracts.EventStateChanged})
	})
}

func (e *Engine) CreateGroup(ctx context.Context, command contracts.CreateGroup) error {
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

func (e *Engine) RenameGroup(ctx context.Context, command contracts.RenameGroup) error {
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

func (e *Engine) DeleteGroup(ctx context.Context, command contracts.DeleteGroup) error {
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

func (e *Engine) ReorderGroup(ctx context.Context, command contracts.ReorderGroup) error {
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
func (e *Engine) newSessionLocked(projectID, title, rootID string) (contracts.Session, error) {
	placeholder := strings.TrimSpace(title) == ""
	if placeholder {
		title = "New conversation"
	}
	if rootID == "" {
		rootID = e.storage.ActiveRootID()
	}
	cwd := ""
	if projectID != "" {
		for _, project := range e.state.Projects {
			if project.ID == projectID {
				cwd = project.Path
				break
			}
		}
		if cwd == "" {
			return contracts.Session{}, errors.New("project not found")
		}
	}
	sessionID, root, err := e.journal.Reserve(rootID)
	if err != nil {
		return contracts.Session{}, err
	}
	attached := false
	defer func() {
		if !attached {
			e.journal.ReleaseEmpty(contracts.Session{ID: sessionID, StorageRootID: rootID, CWD: cwd})
		}
	}()
	if projectID == "" {
		handle, err := os.OpenRoot(root)
		if err != nil {
			return contracts.Session{}, err
		}
		defer handle.Close()
		if err := storage.MkdirRoot(handle, "workspaces", 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return contracts.Session{}, err
		}
		workspace, err := storage.OpenRealDirectory(handle, "workspaces")
		if err != nil {
			return contracts.Session{}, err
		}
		defer workspace.Close()
		cwd = filepath.Join(root, "workspaces", sessionID)
		if err := storage.MkdirRoot(workspace, sessionID, 0700); err != nil {
			_ = storage.RemoveRoot(handle, filepath.Join("sessions", sessionID))
			return contracts.Session{}, err
		}
	}
	now := time.Now()
	session := contracts.Session{
		ID: sessionID, StorageRootID: rootID, Title: title, TitlePlaceholder: placeholder,
		ProjectID: projectID, CWD: cwd, DeviceID: "local", Status: contracts.Idle, CreatedAt: now, UpdatedAt: now,
	}
	selection := e.state.ChoicesFor(projectID).Preferred(e.state.Settings.ModelPicker)
	session.ModelID, session.ReasoningLevel = selection.ModelID, selection.Reasoning
	e.state.Sessions = append([]contracts.Session{session}, e.state.Sessions...)
	e.journal.Transcripts[session.ID] = &sessions.Transcript{}
	e.state.Messages[session.ID] = []contracts.Message{}
	e.journal.MarkDirty(session.ID)
	attached = true
	return session, nil
}
