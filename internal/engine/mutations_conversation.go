package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/reorder"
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

		e.state.Sessions[e.sessionIndex(session.ID)].CreationRequestID = command.RequestID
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

func (e *Engine) forkSession(ctx context.Context, command contracts.ForkSession, checkout *checkoutResult) error {
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID, checkout: checkout}, func(tx *mutation) error {
		parentID := command.SessionID
		index := e.sessionIndex(parentID)
		if index < 0 {
			return errors.New("parent session not found")
		}
		for _, session := range e.state.Sessions {
			if command.RequestID != "" && session.CreationRequestID == command.RequestID {
				return nil
			}
		}
		parent := e.state.Sessions[index]
		if err := e.ensureSessionDataLocked(parentID); err != nil {
			return err
		}
		sessionID, _, err := e.reserveSessionLocked(e.storage.ActiveRootID())
		if err != nil {
			return err
		}
		side := command.Action == contracts.ForkSideChat
		session := parent
		session.ID = sessionID
		session.StorageRootID = e.storage.ActiveRootID()
		session.StorageError = ""
		e.loadedSessions[session.ID] = true
		// A side chat stays a child of its parent; a branch is the user's own
		// conversation and takes a place in the conversation list.
		session.ParentSessionID = ""
		if side {
			session.ParentSessionID = parentID
		}
		session.SubagentType = ""
		session.ParentRunID = ""
		session.RunningSubagents = 0
		session.Goal = nil
		session.CreationRequestID = command.RequestID
		session.SideChat = side
		session.Title = command.Name
		session.TitlePlaceholder = false
		session.Status = contracts.Idle
		session.Pinned = false
		session.PinOrder = 0
		session.SetArchived(false, time.Now())
		session.PlanID = ""
		session.PlanMode = false
		session.Unread = false
		session.LastOutcome = ""
		session.CreatedAt = time.Now()
		session.UpdatedAt = session.CreatedAt
		if session.Title == "" {
			session.Title = "Branch chat"
			if side {
				session.Title = "Side chat"
			}
		}
		if checkout != nil {
			session.ProjectID = checkout.projectID
			session.CWD, session.Branch, session.WorktreeID = checkout.cwd, checkout.branch, checkout.worktreeID
			session.SourceContext = checkout.source
			checkout.accepted = true
		}
		e.state.Sessions = append([]contracts.Session{session}, e.state.Sessions...)
		if err := e.forkSessionLocked(parent, session, ""); err != nil {
			return err
		}
		if checkout != nil {
			e.applyGitProjectLocked(session.ProjectID, checkout.repo)
		}
		e.markSessionDirtyLocked(session.ID)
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
	return e.mutate(ctx, mutationScope{sessionID: command.Session.ID}, func(tx *mutation) error {
		var archivedGoal goalScope
		index := e.sessionIndex(command.Session.ID)
		if index < 0 {
			return errors.New("session not found")
		}
		session := &e.state.Sessions[index]
		change := command.Session
		if session.ManagedExecution() && (change.ModelID != nil || change.ReasoningLevel != nil) {
			return errors.New("managed execution settings are read-only")
		}
		if change.Title != nil {
			e.cancelNamingLocked(session.ID)
			session.Title = *change.Title
			session.TitlePlaceholder = false
		}
		if change.Pinned != nil {
			session.Pinned = *change.Pinned
		}
		if change.Archived != nil {
			session.SetArchived(*change.Archived, time.Now())
			if *change.Archived {
				e.state.Queue = slices.DeleteFunc(e.state.Queue, func(q contracts.QueuedMessage) bool { return q.SessionID == session.ID })
				archivedGoal = e.pauseArchivedGoalLocked(session)
			}
		}
		if change.Unread != nil {
			session.Unread = *change.Unread
		}
		if change.PinOrder != nil {
			session.PinOrder = *change.PinOrder
		}
		if change.GroupID != nil {
			if *change.GroupID != "" && e.sessionGroupIndex(*change.GroupID) < 0 {
				return errors.New("session group not found")
			}
			session.GroupID = *change.GroupID
		}
		if change.GroupOrder != nil {
			session.GroupOrder = *change.GroupOrder
		}
		if change.ModelID != nil || change.ReasoningLevel != nil {
			if err := e.setSessionModelLocked(session, change.ModelID, change.ReasoningLevel); err != nil {
				return err
			}
		}
		tx.afterCommit = func() {
			if archivedGoal.id != "" {
				e.stopGoalWorkLocked(archivedGoal)
			}
		}
		return tx.commit(contracts.Event{Kind: contracts.EventSessionEdited, SessionID: command.Session.ID})
	})
}

func (e *Engine) AcknowledgeSession(ctx context.Context, command contracts.AcknowledgeSession) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		index := e.sessionIndex(command.SessionID)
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
		index := e.sessionIndex(command.ID)
		if index < 0 {
			return errors.New("session not found")
		}
		if e.state.Sessions[index].Archived && !command.Enabled {
			e.state.Sessions[index].UpdatedAt = time.Now()
		}
		e.state.Sessions[index].SetArchived(command.Enabled, time.Now())
		if command.Enabled {
			e.state.Queue = slices.DeleteFunc(e.state.Queue, func(q contracts.QueuedMessage) bool { return q.SessionID == command.ID })
			archivedGoal = e.pauseArchivedGoalLocked(&e.state.Sessions[index])
		}
		tx.afterCommit = func() {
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
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		return e.deleteSessionLocked(command.ID)
	})
}

func (e *Engine) RetrySessionStorage(ctx context.Context, command contracts.RetrySessionStorage) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		if err := e.ensureSessionDataLocked(command.SessionID); err != nil {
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
		if err := e.reorderSessionLocked(command); err != nil {
			return err
		}
		for _, session := range e.groupMembersLocked(command.Reorder.GroupID) {
			tx.required = append(tx.required, session.ID)
		}
		return tx.commit(contracts.Event{Kind: contracts.EventSessionEdited})
	})
}

func (e *Engine) ReorderProjectSession(ctx context.Context, command contracts.ReorderProjectSession) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		ids, err := e.reorderProjectSessionLocked(command.Reorder)
		if err != nil {
			return err
		}
		tx.required = append(tx.required, ids...)
		return tx.commit(contracts.Event{Kind: contracts.EventStateChanged})
	})
}

func (e *Engine) CreateGroup(ctx context.Context, command contracts.CreateGroup) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		title := strings.TrimSpace(command.Text)
		if title == "" {
			return errors.New("group title is required")
		}
		order := 0
		for _, group := range e.state.SessionGroups {
			order = max(order, group.Order+1)
		}
		e.state.SessionGroups = append(e.state.SessionGroups, contracts.SessionGroup{ID: id("group"), Title: title, Order: order})
		return tx.commit(contracts.Event{Kind: contracts.EventSessionGroupsChanged})
	})
}

func (e *Engine) RenameGroup(ctx context.Context, command contracts.RenameGroup) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		index := e.sessionGroupIndex(command.ID)
		if index < 0 {
			return errors.New("session group not found")
		}
		title := strings.TrimSpace(command.Text)
		if title == "" {
			return errors.New("group title is required")
		}
		e.state.SessionGroups[index].Title = title
		return tx.commit(contracts.Event{Kind: contracts.EventSessionGroupsChanged})
	})
}

func (e *Engine) DeleteGroup(ctx context.Context, command contracts.DeleteGroup) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		index := e.sessionGroupIndex(command.ID)
		if index < 0 {
			return errors.New("session group not found")
		}
		removed := e.state.SessionGroups[index].ID
		memberIDs := make([]string, 0)
		for _, session := range e.state.Sessions {
			if session.GroupID == removed {
				memberIDs = append(memberIDs, session.ID)
			}
		}
		memberSet := make(map[string]struct{}, len(memberIDs))
		for _, sessionID := range memberIDs {
			memberSet[sessionID] = struct{}{}
			if err := e.ensureSessionDataLocked(sessionID); err != nil {
				return err
			}
		}
		tx.required = append(tx.required, memberIDs...)
		e.state.SessionGroups = slices.Delete(e.state.SessionGroups, index, index+1)
		for i := range e.state.Sessions {
			if _, ok := memberSet[e.state.Sessions[i].ID]; ok {
				e.state.Sessions[i].GroupID = ""
				e.state.Sessions[i].GroupOrder = 0
				e.markSessionDirtyLocked(e.state.Sessions[i].ID)
			}
		}
		return tx.commit(contracts.Event{Kind: contracts.EventSessionGroupsChanged})
	})
}

func (e *Engine) ReorderGroup(ctx context.Context, command contracts.ReorderGroup) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		groups, err := reorder.Move(e.state.SessionGroups, command.Reorder.SourceID, command.Reorder.TargetID, command.Reorder.After,
			func(group contracts.SessionGroup) string { return group.ID })
		if err != nil {
			return err
		}
		for i := range groups {
			groups[i].Order = i
		}
		e.state.SessionGroups = groups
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
	sessionID, root, err := e.reserveSessionLocked(rootID)
	if err != nil {
		return contracts.Session{}, err
	}
	attached := false
	defer func() {
		if !attached {
			e.releaseEmptySessionDirectories(contracts.Session{ID: sessionID, StorageRootID: rootID, CWD: cwd})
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
		workspace, err := openRealDirectory(handle, "workspaces")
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
	if len(e.state.Models) > 0 {
		session.ModelID = e.state.Models[0].ID
	}
	// 新会话插在列表首位：移动端按快照顺序渲染。条目级 upsert 用
	// position:"head" 表达同一件事（见 patch.go 的 patchEntryOpKinds），
	// 两边顺序因此逐字段相等。
	e.state.Sessions = append([]contracts.Session{session}, e.state.Sessions...)
	e.loadedSessions[session.ID] = true
	e.state.Messages[session.ID] = []contracts.Message{}
	e.history[session.ID], e.context[session.ID] = []model.Message{}, []model.Message{}
	e.markSessionDirtyLocked(session.ID)
	attached = true
	return session, nil
}
