package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/streamtext"
)

func (e *Engine) applyAgentEvent(sessionID, runID string, current *string, event agent.Event) error {
	prepared := e.prepareToolChange(sessionID, runID, event)
	var plans []netChangePlan
	if len(prepared.changes) > 0 {
		for {
			e.mu.Lock()
			plans = e.netChangePlansLocked(sessionID, prepared.changes)
			e.mu.Unlock()
			for i := range plans {
				plans[i].compute()
			}
			e.mu.Lock()
			if e.netChangePlansCurrentLocked(sessionID, plans) {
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
			run.edits = make(map[string]editBefore)
		}
		run.edits[prepared.id] = *prepared.before
	}
	if prepared.ended {
		delete(run.edits, prepared.id)
	}
	return e.applyAgentEventLocked(sessionID, runID, current, event, prepared.changes, plans)
}

func (e *Engine) applyAgentEventLocked(sessionID, runID string, current *string, event agent.Event, changes []contracts.Change, plans []netChangePlan) error {
	switch event.(type) {
	case agent.MessageStarted, agent.MessageRetry:
		e.setCompactingLocked(sessionID, runID, false, "")
	}
	messages := e.state.Messages[sessionID]
	if _, ok := event.(agent.MessageStarted); ok {
		message := contracts.Message{ID: id("message"), SessionID: sessionID, TurnID: runID, Role: "assistant", CreatedAt: time.Now(), Streaming: true}
		if run := e.runs[sessionID]; run != nil {
			message.ModelID = run.selection.ModelID
		}
		*current = message.ID
		if run := e.runs[sessionID]; run != nil {
			run.messageID, run.messageIndex = message.ID, len(messages)
			run.textBlocks = [2]streamtext.Buffer{}
		}
		e.state.Messages[sessionID] = append(messages, message)
		e.publishLocked(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: sessionID, RunID: runID, Message: &message})
		return nil
	}
	index := -1
	run := e.runs[sessionID]
	if run != nil && run.messageID == *current && run.messageIndex < len(messages) && messages[run.messageIndex].ID == *current {
		index = run.messageIndex
	} else {
		for i := range messages {
			if messages[i].ID == *current {
				index = i
				break
			}
		}
	}
	if index < 0 {
		return errors.New("assistant message is unavailable")
	}
	message := &messages[index]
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
			message.Blocks = append(message.Blocks, contracts.Block{ID: id("block"), Kind: "text", Text: event.Text})
		}
	case agent.MessageRetry:
		message.Blocks = nil
		message.Streaming = true
	case agent.MessageDelta:
		for partIndex, part := range []struct{ kind, text string }{{"reasoning", event.Reasoning}, {"text", event.Text}} {
			if part.text == "" {
				continue
			}
			at := time.Now()
			block := message.StreamBlock(part.kind, at)
			if run != nil {
				block.Text = run.textBlocks[partIndex].Append(block.Text, part.text)
			} else {
				block.Text += part.text
			}
			e.publishLocked(contracts.Event{Kind: contracts.EventMessageDelta, SessionID: sessionID, RunID: runID, MessageID: message.ID, DeltaAt: at, BlockKind: part.kind, Text: part.text})
		}
		return nil
	case agent.MessageEnded:
		message.FinishThinking(time.Now())
		// One message.end closes a single model round, not the turn: the
		// round's pending tool calls run straight after it. The message stays
		// Streaming until the run settles, so a turn that is still working
		// keeps its live activity group open between rounds.
		message.Usage = contracts.Usage{InputTokens: event.Usage.Input, OutputTokens: event.Usage.Output, CachedTokens: event.Usage.Cached, ContextTokens: event.Usage.Input}
		if index := e.sessionIndex(sessionID); index >= 0 {
			if run := e.runs[sessionID]; run != nil {
				m := run.model
				message.Usage.ContextLimit = m.ContextWindow
				message.Usage.Cost = (float64(event.Usage.Input)*m.InputPrice + float64(event.Usage.Output)*m.OutputPrice) / 1_000_000
				reported := event.Usage.Known || event.Usage.Input > 0
				// Keep the last measured usage and its matching window together
				// until a model reports a new input count.
				if reported || e.state.ContextUsage[sessionID].Tokens == nil {
					usage := contracts.ContextUsage{}
					if reported {
						tokens := uint64(max(event.Usage.Input, 0))
						usage.Tokens = &tokens
					}
					if m.ContextWindow > 0 {
						window := uint64(m.ContextWindow)
						usage.Window = &window
					}
					e.state.ContextUsage[sessionID] = usage
				}
			}
		}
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
		for i := range message.Blocks {
			block := &message.Blocks[i]
			if block.Tool != nil && block.Tool.ID == event.Call.ID {
				now := time.Now()
				block.Tool.Output = event.Output
				block.Tool.IsError = event.Error
				block.Tool.Status = "completed"
				if event.Error {
					block.Tool.Status = "failed"
				}
				block.Tool.FinishedAt = &now
				// A file edit and a patch block show their own change; an exec
				// block keeps its redirected writes in the change list only, so
				// the engine never reports a command as a file edit.
				if index := e.sessionIndex(sessionID); index >= 0 {
					e.installNetChangesLocked(e.state.Sessions[index], plans)
					if run != nil {
						run.recordReplyFiles(changes)
					}
				}
				if len(changes) > 0 && carriesToolDiff(block.Tool.Kind) {
					block.Tool.Diff = &changes[0]
				}
				if block.Tool.Kind == contracts.ToolReadFile {
					block.Tool.ReadLines = readLineCount(event.Data)
				}
				if block.Tool.Kind == contracts.ToolTaskOutput && !event.Error {
					taskOutputPresentation(block.Tool, event.Data)
				}
				if block.Tool.Kind == contracts.ToolTaskStop && !event.Error {
					taskStopPresentation(block.Tool, event.Data)
				}
				if (block.Tool.Kind == contracts.ToolGoalRead || block.Tool.Kind == contracts.ToolGoalUpdate || block.Tool.Kind == contracts.ToolGoalCreate) && !event.Error {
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
