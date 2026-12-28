package host

import (
	"context"
	"errors"
	"slices"
	"time"

	"gcode/internal/contracts"
	sessions "gcode/internal/session"
	sessionstore "gcode/internal/session/store"
	"gcode/internal/session/tree"
)

var _ tree.Service = (*Host)(nil)

func (e *Host) SessionTree(ctx context.Context, sessionID string) (tree.View, error) {
	e.mu.Lock()
	if err := e.checkLocked(ctx); err != nil {
		e.mu.Unlock()
		return tree.View{}, err
	}
	i := e.state.SessionIndex(sessionID)
	if i < 0 {
		e.mu.Unlock()
		return tree.View{}, errors.New("session not found")
	}
	// An appended turn cannot change this published prefix.
	session, record := e.state.Sessions[i], e.journal.Records[sessionID]
	e.mu.Unlock()
	return e.journal.Tree(ctx, session, record)
}

func (e *Host) selectedSessionLocked(session contracts.Session, nodeID string) (sessionstore.Record, tree.Revision, error) {
	var disk sessionstore.Record
	var revision tree.Revision
	record := e.journal.Records[session.ID]
	err := e.withStateUnlocked(false, func() error {
		var err error
		disk, revision, err = e.journal.SelectNode(session, record, nodeID)
		return err
	})
	return disk, revision, err
}

func (e *Host) SwitchSessionNode(ctx context.Context, sessionID, nodeID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.evictIdleSessionsLocked()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	if nodeID == "" {
		return errors.New("session node is required")
	}
	if err := e.journal.EnsureLoaded(sessionID); err != nil {
		return err
	}
	index := e.state.SessionIndex(sessionID)
	current := e.state.Sessions[index]
	if e.runs[sessionID] != nil || current.ManagedExecution() || current.Status == contracts.Working || current.Status == contracts.AwaitingInput || current.RunningSubagents > 0 ||
		current.Goal != nil && current.Goal.Status == contracts.GoalActive ||
		slices.ContainsFunc(e.state.Queue, func(q contracts.QueuedMessage) bool { return q.SessionID == sessionID }) ||
		e.hasBackgroundTasksLocked(sessionID) {
		return tree.ErrBusy
	}
	messages := e.state.Messages[sessionID]
	if _, dirty := e.journal.Dirty[sessionID]; dirty {
		if err := e.persistLocked(sessionID); err != nil {
			return err
		}
	}
	disk, revision, err := e.selectedSessionLocked(current, nodeID)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if len(messages) > 0 && messages[len(messages)-1].ID == nodeID {
		return nil
	}
	transcript := e.journal.Transcripts[sessionID]
	previous, usage := *transcript, e.state.ContextUsage[sessionID]
	updated := current
	updated.UpdatedAt = time.Now()
	updated.Status, updated.LastOutcome = contracts.Idle, ""
	e.state.Sessions[index] = updated
	e.state.Messages[sessionID] = disk.Messages
	*transcript = sessions.Transcript{History: disk.History, Context: disk.Context, Prompt: disk.Prompt}
	e.state.ContextUsage[sessionID] = disk.ContextUsage
	defer e.journal.Navigate(sessionID, nodeID, revision)()
	if err = e.persistLocked(sessionID); err != nil {
		e.state.Sessions[index] = current
		e.state.Messages[sessionID] = messages
		*transcript, e.state.ContextUsage[sessionID] = previous, usage
		delete(e.journal.Dirty, sessionID)
		return err
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventSessionNavigated, SessionID: sessionID})
	return nil
}
