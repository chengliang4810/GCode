package host

import (
	"context"
	"errors"
	"gcode/internal/workspace"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	sessions "gcode/internal/session"
)

func (e *Host) applyAgentEvent(sessionID, runID string, event agent.Event) error {
	if delta, ok := event.(agent.MessageDelta); ok {
		e.mu.view.Lock()
		if e.persistLiveRead {
			defer e.mu.view.Unlock()
			return e.applyAgentEventLocked(sessionID, runID, delta, preparedToolChange{}, nil)
		}
		e.mu.view.Unlock()
	}
	prepared := e.prepareToolChange(sessionID, runID, event)
	var plans workspace.ChangePlans
	if len(prepared.changes) > 0 {
		for {
			e.mu.Lock()
			plans = workspace.PlanChanges(e.state.Changes, sessionID, prepared.changes)
			e.mu.Unlock()
			plans.Compute()
			e.mu.Lock()
			if plans.Current(e.state.Changes, sessionID) {
				break
			}
			e.mu.Unlock()
		}
	} else {
		e.mu.Lock()
	}
	defer e.mu.Unlock()
	run := e.runs[sessionID]
	if run == nil || run.ID != runID || prepared.run != nil && run != prepared.run {
		return context.Canceled
	}
	if prepared.before != nil {
		if run.Edits == nil {
			run.Edits = make(map[string]workspace.Before)
		}
		run.Edits[prepared.id] = *prepared.before
	}
	if prepared.ended {
		delete(run.Edits, prepared.id)
	}
	return e.applyAgentEventLocked(sessionID, runID, event, prepared, plans)
}

func (e *Host) applyAgentEventLocked(sessionID, runID string, event agent.Event, prepared preparedToolChange, plans workspace.ChangePlans) error {
	run := e.runs[sessionID]
	if run == nil || run.ID != runID {
		return context.Canceled
	}
	if run.Subagent != nil {
		run.Subagent.LastActivity = time.Now()
	}
	switch event.(type) {
	case agent.MessageStarted, agent.MessageRetry:
		e.setCompactingLocked(sessionID, runID, false, "")
	}
	messages := e.state.Messages[sessionID]
	if _, ok := event.(agent.MessageStarted); ok {
		if message := run.Reply.Current(messages); message != nil && run.Reply.Index == len(messages)-1 && message.TurnID == runID && message.Role == "assistant" {
			message.Streaming = true
			run.Reply.Continue(message)
			changed := *message
			e.publishLocked(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: sessionID, RunID: runID, Message: &changed})
			return nil
		}
		message := contracts.Message{ID: contracts.NewID("message"), SessionID: sessionID, TurnID: runID, Role: "assistant", CreatedAt: time.Now(), Streaming: true}
		message.ModelID = run.Selection.ModelID
		run.Reply.Start(message.ID, len(messages))
		e.state.Messages[sessionID] = append(messages, message)
		e.publishLocked(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: sessionID, RunID: runID, Message: &message})
		return nil
	}
	message := run.Reply.Current(messages)
	if message == nil {
		return errors.New("assistant message is unavailable")
	}
	switch event := event.(type) {
	case agent.MessageDisplay:
		sessions.ReplaceDisplay(message, event.Text)
	case agent.MessageRetry:
		run.Reply.Retry(message)
	case agent.MessageDelta:
		run.Reply.Append(message, event, e.publishLocked)
		e.journal.MarkDirty(sessionID)
		return nil
	case agent.MessageEnded:
		e.state.ContextUsage[sessionID] = sessions.FinishReply(message, event, run.Model, e.state.ContextUsage[sessionID])
	case agent.ToolStarted, agent.ToolInputChanged:
		tool := prepared.tool
		if tool.Kind == contracts.ToolTaskOutput || tool.Kind == contracts.ToolTaskStop || tool.Kind == contracts.ToolTaskStatus {
			tool.Summary = e.taskNameLocked(sessionID, tool.TaskID)
		}
		_, changed := event.(agent.ToolInputChanged)
		sessions.ShowTool(message, tool, changed)
	case agent.ToolEnded:
		if run.Subagent != nil {
			run.Subagent.LastTool = event.Call.Name
		}
		run.Continuation.Tool(event.Err == nil, errors.Is(event.Err, agent.ErrShellUnavailable))
		if sessions.FinishTool(message, event, time.Now(), prepared.changes) && len(prepared.changes) > 0 {
			if index := e.state.SessionIndex(sessionID); index >= 0 {
				plans.Apply(&e.state, e.state.Sessions[index])
				run.ReplyChanges.Record(prepared.changes)
			}
		}
	}
	changed := *message
	// publishLocked synchronously projects and gives each subscriber its own
	// block payload before releasing the host lock.
	e.publishLocked(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: sessionID, RunID: runID, Message: &changed})
	return nil
}
