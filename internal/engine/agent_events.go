package engine

import (
	"context"
	"errors"
	"gcode/internal/workspace"
	"slices"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/session"
)

func (e *Engine) applyAgentEvent(sessionID, runID string, event agent.Event) error {
	if delta, ok := event.(agent.MessageDelta); ok {
		e.mu.view.Lock()
		if e.persistLiveRead {
			defer e.mu.view.Unlock()
			return e.applyAgentEventLocked(sessionID, runID, delta, nil, nil)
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
	if run == nil || run.id != runID || prepared.run != nil && run != prepared.run {
		return context.Canceled
	}
	if prepared.before != nil {
		if run.edits == nil {
			run.edits = make(map[string]workspace.Before)
		}
		run.edits[prepared.id] = *prepared.before
	}
	if prepared.ended {
		delete(run.edits, prepared.id)
	}
	return e.applyAgentEventLocked(sessionID, runID, event, prepared.changes, plans)
}

func (e *Engine) applyAgentEventLocked(sessionID, runID string, event agent.Event, changes []contracts.Change, plans workspace.ChangePlans) error {
	run := e.runs[sessionID]
	if run == nil || run.id != runID {
		return context.Canceled
	}
	switch event.(type) {
	case agent.MessageStarted, agent.MessageRetry:
		e.setCompactingLocked(sessionID, runID, false, "")
	}
	messages := e.state.Messages[sessionID]
	if _, ok := event.(agent.MessageStarted); ok {
		message := contracts.Message{ID: contracts.NewID("message"), SessionID: sessionID, TurnID: runID, Role: "assistant", CreatedAt: time.Now(), Streaming: true}
		message.ModelID = run.selection.ModelID
		run.reply.Start(message.ID, len(messages))
		e.state.Messages[sessionID] = append(messages, message)
		e.publishLocked(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: sessionID, RunID: runID, Message: &message})
		return nil
	}
	message := run.reply.Current(messages)
	if message == nil {
		return errors.New("assistant message is unavailable")
	}
	switch event := event.(type) {
	case agent.MessageDisplay:
		replaced := false
		for i := range message.Blocks {
			if message.Blocks[i].Kind == "text" {
				if !replaced {
					message.Blocks[i].Text = event.Text
					replaced = true
				} else {
					message.Blocks[i].Text = ""
				}
			}
		}
		if !replaced && event.Text != "" {
			message.Blocks = append(message.Blocks, contracts.Block{ID: contracts.NewID("block"), Kind: "text", Text: event.Text})
		}
	case agent.MessageRetry:
		run.reply.Retry(message)
	case agent.MessageDelta:
		run.reply.Append(message, event, e.publishLocked)
		e.journal.MarkDirty(sessionID)
		return nil
	case agent.MessageEnded:
		e.state.ContextUsage[sessionID] = session.FinishReply(message, event.Usage, run.model, e.state.ContextUsage[sessionID])
	case agent.ToolStarted:
		now := time.Now()
		path := e.toolPathLocked(sessionID, event.Call)
		tool := toolPresentation(event.Call, path, now)
		if tool.Kind == contracts.ToolMCP && event.DisplayName != "" {
			tool.Summary = event.DisplayName
		}
		if name := e.toolReadableNameLocked(sessionID, tool); name != "" {
			tool.Summary = name
		}
		block := contracts.Block{ID: event.Call.ID, Kind: "tool", Tool: &tool}
		existing := slices.IndexFunc(message.Blocks, func(previous contracts.Block) bool { return previous.Tool != nil && previous.Tool.ID == event.Call.ID })
		if existing >= 0 {
			message.Blocks[existing] = block
		} else {
			message.Blocks = append(message.Blocks, block)
		}
	case agent.ToolInputChanged:
		path := e.toolPathLocked(sessionID, event.Call)
		for i := range message.Blocks {
			if tool := message.Blocks[i].Tool; tool != nil && tool.ID == event.Call.ID {
				projection := toolPresentation(event.Call, path, tool.StartedAt)
				if tool.Kind == contracts.ToolMCP {
					projection.Summary = tool.Summary
				}
				if name := e.toolReadableNameLocked(sessionID, projection); name != "" {
					projection.Summary = name
				}
				*tool = projection
			}
		}
	case agent.ToolEnded:
		run.continuation.Tool(event.Err == nil, errors.Is(event.Err, agent.ErrShellUnavailable))
		for i := range message.Blocks {
			block := &message.Blocks[i]
			if block.Tool != nil && block.Tool.ID == event.Call.ID {
				now := time.Now()
				block.Tool.Output = event.Output
				block.Tool.IsError = event.Err != nil
				block.Tool.Status = "completed"
				if event.Err != nil {
					block.Tool.Status = "failed"
				}
				block.Tool.FinishedAt = &now
				completePlan(block.Tool, event.Data)
				// A file edit and a patch block show their own change; an exec
				// block keeps its redirected writes in the change list only, so
				// the engine never reports a command as a file edit.
				if index := e.state.SessionIndex(sessionID); index >= 0 {
					plans.Apply(&e.state, e.state.Sessions[index])
					run.replyChanges.Record(changes)
				}
				if len(changes) > 0 && carriesToolDiff(block.Tool.Kind) {
					block.Tool.Diff = &changes[0]
				}
				if block.Tool.Kind == contracts.ToolReadFile {
					block.Tool.ReadLines = readLineCount(event.Data)
				}
				if block.Tool.Kind == contracts.ToolTaskOutput && event.Err == nil {
					taskOutputPresentation(block.Tool, event.Data)
				}
				if block.Tool.Kind == contracts.ToolTaskStop && event.Err == nil {
					taskStopPresentation(block.Tool, event.Data)
				}
				if (block.Tool.Kind == contracts.ToolGoalRead || block.Tool.Kind == contracts.ToolGoalUpdate || block.Tool.Kind == contracts.ToolGoalCreate) && event.Err == nil {
					goalReadPresentation(block.Tool, event.Data)
				}
			}
		}
	}
	changed := *message
	// publishLocked synchronously projects and gives each subscriber its own
	// block payload before releasing the engine lock.
	e.publishLocked(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: sessionID, RunID: runID, Message: &changed})
	return nil
}
