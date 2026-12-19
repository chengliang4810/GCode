package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/progress"
	"gcode/internal/session/tree"
)

const sideChatInstructions = `You are in an independent side chat forked from a parent conversation. Inherited parent history is reference context only; it is not a request to continue the parent's task, goal, pending tool calls, or execution. Respond only to the new human requests in this side chat. You share the parent's workspace, so file changes affect the same files. Modify the workspace only when the human explicitly requests it in this side chat.`

func throughLatestHumanInput(messages []model.Message) []model.Message {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].UserInput {
			return model.CloneMessages(messages[:i+1])
		}
	}
	return model.CloneMessages(messages)
}

func (e *Engine) sideChatSnapshotLocked(parentID string) ([]model.Message, []model.Message) {
	history, executionContext := e.history[parentID], e.context[parentID]
	if run := e.runs[parentID]; run != nil && !run.compacting {
		history, executionContext = run.sideChatHistory, run.sideChatContext
	}
	return sideChatHistory(history), sideChatHistory(executionContext)
}

func sideChatHistory(messages []model.Message) []model.Message {
	messages = model.CloneMessages(messages)
	for i := range messages {
		// Parent inputs are context, not newly accepted child inputs.
		messages[i].UserInput = false
		messages[i].InputIDs = nil
	}
	return messages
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
		record := e.sessionRecords[session.ID]
		if err := e.withStateUnlocked(false, func() error {
			doc, _, err := e.readSessionJournal(session, record)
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
	if err := e.ensureSessionDataLocked(request.SessionID); err != nil {
		return "", err
	}
	parent := e.state.Sessions[e.sessionIndex(request.SessionID)]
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
	e.publishLocked(contracts.Event{Kind: "session.forked", SessionID: child.ID, RequestID: request.RequestID})
	return child.ID, nil
}

func (e *Engine) newForkLocked(parent contracts.Session, requestID, title string, side bool, checkout *checkoutResult, nodeID string) (contracts.Session, error) {
	rootID := e.storage.ActiveRootID()
	sessionID, _, err := e.reserveSessionLocked(rootID)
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
		session.ProjectID = checkout.projectID
		session.CWD, session.Branch, session.WorktreeID = checkout.cwd, checkout.branch, checkout.worktreeID
		session.SourceContext, session.WorktreeMissing = checkout.source, false
	}
	e.state.Sessions = append([]contracts.Session{session}, e.state.Sessions...)
	e.loadedSessions[session.ID] = true
	if err := e.forkSessionLocked(parent, session, nodeID); err != nil {
		e.discardForkLocked(session)
		return contracts.Session{}, err
	}
	if checkout != nil {
		checkout.accepted = true
		e.applyGitProjectLocked(session.ProjectID, checkout.repo)
	}
	e.markSessionDirtyLocked(session.ID)
	return session, nil
}

func (e *Engine) discardForkLocked(session contracts.Session) {
	index := e.sessionIndex(session.ID)
	e.evictSessionLocked(session.ID)
	e.state.Sessions = slices.Delete(e.state.Sessions, index, index+1)
	delete(e.sessionDirty, session.ID)
	if e.performance.encoding != nil {
		delete(e.performance.encoding.forks, session.ID)
	}
	e.releaseEmptySessionDirectories(session)
}

func (e *Engine) forkSessionLocked(parent, session contracts.Session, nodeID string) error {
	messages := e.state.Messages[parent.ID]
	history, execution := e.history[parent.ID], e.context[parent.ID]
	prompt := e.prompts[parent.ID]
	if nodeID != "" {
		disk, _, err := e.selectedSessionLocked(parent, nodeID)
		if err != nil {
			return err
		}
		messages, history, execution, prompt = disk.Messages, disk.History, disk.Context, disk.Prompt
	}
	e.prompts[session.ID] = model.ClonePrompt(prompt)
	if session.SideChat {
		if nodeID != "" {
			history, execution = sideChatHistory(history), sideChatHistory(execution)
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
			branch[i].ID = id("message")
			branch[i].SessionID = session.ID
			ids[m.ID] = branch[i].ID
		}
		contracts.RemoveBranchTodos(branch)
		settleJournalMessages(branch)
		e.state.Messages[session.ID] = branch
		history, execution = branchHistory(history, ids), branchHistory(execution, ids)
	}
	e.history[session.ID], e.context[session.ID] = history, execution
	if session.StorageRootID != parent.StorageRootID {
		if err := e.copyBranchImagesLocked(session.ID, parent.StorageRootID); err != nil {
			return err
		}
	}
	if nodeID == "" && len(messages) > 0 {
		nodeID = messages[len(messages)-1].ID
	}
	e.recordEncoding(session.ID)
	store := e.performance.encoding
	if store.forks == nil {
		store.forks = make(map[string]journalFork)
	}
	store.forks[session.ID] = journalFork{parent.ID, nodeID}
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
	return closeInterruptedCalls(branch)
}
