package engine

import (
	"context"
	"errors"
	"gcode/internal/gitworkspace"
	sessions "gcode/internal/session"
	sessionstore "gcode/internal/session/store"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/progress"
	"gcode/internal/session/tree"
)

func (e *Engine) sideChatSnapshotLocked(parentID string) ([]model.Message, []model.Message) {
	if run := e.runs[parentID]; run != nil && !run.compacting {
		return run.sideChat.SideChat()
	}
	return e.journal.Transcripts[parentID].SideChat()
}

func (e *Engine) ForkSessionNode(ctx context.Context, request tree.Fork) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.evictIdleSessionsLocked()
	if err := e.checkLocked(ctx); err != nil {
		return "", err
	}
	if request.SessionID == "" || request.NodeID == "" || strings.TrimSpace(request.RequestID) == "" {
		return "", errors.New("session, node and request IDs are required")
	}
	for _, session := range e.state.Sessions {
		if session.CreationRequestID != request.RequestID {
			continue
		}
		record := e.journal.Records[session.ID]
		if err := e.withStateUnlocked(false, func() error {
			doc, _, err := e.journal.ReadJournal(session, record)
			if err != nil {
				return err
			}
			if doc.Header.ParentSession != request.SessionID || doc.Header.ParentEntry != request.NodeID || session.SideChat != request.SideChat {
				return errors.New("request ID already belongs to another conversation")
			}
			return nil
		}); err != nil {
			return "", err
		}
		return session.ID, nil
	}
	if err := e.journal.EnsureLoaded(request.SessionID); err != nil {
		return "", err
	}
	parent := e.state.Sessions[e.state.SessionIndex(request.SessionID)]
	if !parent.TopLevel() || parent.Archived {
		return "", errors.New("cannot branch from this conversation")
	}
	child, err := e.newForkLocked(parent, request.RequestID, strings.TrimSpace(request.Title), request.SideChat, nil, request.NodeID)
	if err != nil {
		return "", err
	}
	if err = ctx.Err(); err == nil {
		err = e.persistLocked(child.ID)
	}
	if err != nil {
		e.discardForkLocked(child)
		e.refreshStatisticsLocked()
		return "", err
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventSessionForked, SessionID: child.ID, RequestID: request.RequestID})
	return child.ID, nil
}

func (e *Engine) newForkLocked(parent contracts.Session, requestID, title string, side bool, checkout *gitworkspace.Checkout, nodeID string) (contracts.Session, error) {
	rootID := e.storage.ActiveRootID()
	sessionID, _, err := e.journal.Reserve(rootID)
	if err != nil {
		return contracts.Session{}, err
	}
	now := time.Now()
	session := contracts.Session{
		ID: sessionID, StorageRootID: rootID, CreationRequestID: requestID, Title: title,
		Status: contracts.Idle, CreatedAt: now, UpdatedAt: now, SideChat: side,
		DeviceID: parent.DeviceID, ProjectID: parent.ProjectID, ModelID: parent.ModelID,
		ReasoningLevel: parent.ReasoningLevel, CWD: parent.CWD,
		Branch: parent.Branch, WorktreeID: parent.WorktreeID, WorktreeMissing: parent.WorktreeMissing,
		SourceContext: parent.SourceContext, GroupID: parent.GroupID, GroupOrder: parent.GroupOrder, ProjectOrder: parent.ProjectOrder,
	}
	if side {
		session.ParentSessionID = parent.ID
	}
	if session.Title == "" {
		session.Title = "Branch chat"
		if side {
			session.Title = "Side chat"
		}
	}
	if checkout != nil {
		session.ProjectID = checkout.ProjectID
		session.CWD, session.Branch, session.WorktreeID = checkout.CWD, checkout.Branch, checkout.WorktreeID
		session.SourceContext, session.WorktreeMissing = checkout.Source, false
	}
	e.state.Sessions = append([]contracts.Session{session}, e.state.Sessions...)
	e.journal.Transcripts[session.ID] = &sessions.Transcript{}
	if err := e.forkSessionLocked(parent, session, nodeID); err != nil {
		e.discardForkLocked(session)
		return contracts.Session{}, err
	}
	if checkout != nil {
		checkout.Accepted = true
		checkout.Repo.Apply(&e.state, session.ProjectID)
	}
	e.journal.MarkDirty(session.ID)
	return session, nil
}

func (e *Engine) discardForkLocked(session contracts.Session) {
	index := e.state.SessionIndex(session.ID)
	e.evictSessionLocked(session.ID)
	e.state.Sessions = slices.Delete(e.state.Sessions, index, index+1)
	delete(e.journal.Dirty, session.ID)
	e.journal.ReleaseEmpty(session)
}

func (e *Engine) forkSessionLocked(parent, session contracts.Session, nodeID string) error {
	messages := e.state.Messages[parent.ID]
	history, execution := e.journal.Transcripts[parent.ID].History, e.journal.Transcripts[parent.ID].Context
	prompt := e.journal.Transcripts[parent.ID].Prompt
	if nodeID != "" {
		disk, _, err := e.selectedSessionLocked(parent, nodeID)
		if err != nil {
			return err
		}
		messages, history, execution, prompt = disk.Messages, disk.History, disk.Context, disk.Prompt
	}
	e.journal.Transcripts[session.ID].Prompt = model.ClonePrompt(prompt)
	if session.SideChat {
		if nodeID != "" {
			history, execution = sessions.ParentContext(history), sessions.ParentContext(execution)
		} else {
			history, execution = e.sideChatSnapshotLocked(parent.ID)
			if run := e.runs[parent.ID]; run != nil && !run.compacting {
				for i := len(messages) - 1; i >= 0; i-- {
					if messages[i].Role == "user" {
						nodeID = messages[i].ID
						break
					}
				}
			}
		}
		e.state.Messages[session.ID] = []contracts.Message{}
	} else {
		branch := make([]contracts.Message, len(messages))
		ids := make(map[string]string, len(messages))
		for i, m := range messages {
			branch[i] = m.Clone()
			branch[i].ID = contracts.NewID("message")
			branch[i].SessionID = session.ID
			ids[m.ID] = branch[i].ID
		}
		contracts.RemoveBranchTodos(branch)
		sessions.SettleJournal(branch)
		e.state.Messages[session.ID] = branch
		history, execution = branchHistory(history, ids), branchHistory(execution, ids)
	}
	e.journal.Transcripts[session.ID].History, e.journal.Transcripts[session.ID].Context = history, execution
	if session.StorageRootID != parent.StorageRootID {
		if err := e.copyBranchImagesLocked(session.ID, parent.StorageRootID); err != nil {
			return err
		}
	}
	if nodeID == "" && len(messages) > 0 {
		nodeID = messages[len(messages)-1].ID
	}
	e.journal.Fork(session.ID, parent.ID, nodeID)
	return nil
}

func branchHistory(source []model.Message, ids map[string]string) []model.Message {
	branch := progress.CloneBranch(source)
	for i := range branch {
		for j, inputID := range branch[i].InputIDs {
			if replacement, ok := ids[inputID]; ok {
				branch[i].InputIDs[j] = replacement
			}
		}
	}
	return sessions.CloseInterruptedCalls(branch)
}

func (e *Engine) copyBranchImagesLocked(sessionID, sourceRoot string) error {
	disk := sessionstore.Record{History: e.journal.Transcripts[sessionID].History, Context: e.journal.Transcripts[sessionID].Context}
	err := e.withStateUnlocked(false, func() error {
		return e.journal.ResolveImages(sourceRoot, &disk)
	})
	if err != nil {
		return err
	}
	e.journal.Transcripts[sessionID].History, e.journal.Transcripts[sessionID].Context = disk.History, disk.Context
	return nil
}
