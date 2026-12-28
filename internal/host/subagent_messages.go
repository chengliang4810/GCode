package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	sessions "gcode/internal/session"
	"gcode/internal/session/delegation"
)

func (e *Host) subagentMessageTool(id string, run *sessions.Execution, profiles []contracts.SubagentProfile) agent.Tool {
	child := run.Subagent
	return sessionTool{definition: delegation.MessageDefinition(child != nil), execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
		input, err := delegation.ParseMessage(raw, child != nil)
		if err != nil {
			return model.ToolOutput{}, err
		}
		var resumed *delegation.Child
		e.mu.Lock()
		defer func() {
			e.mu.Unlock()
			// Keep the caller's hook context alive through SubagentStart.
			resumed.WaitStarted()
		}()
		if err := e.checkLocked(ctx); err != nil {
			return model.ToolOutput{}, err
		}
		if e.runs[id] != run {
			return model.ToolOutput{}, errors.New("sender is no longer running")
		}
		select {
		case <-run.Stopping():
			return model.ToolOutput{}, context.Canceled
		default:
		}
		if child != nil {
			if child.Closing || run.Goal.ID != "" && !e.goalLocked(run.Goal).Running() {
				return model.ToolOutput{}, errors.New("subagent is no longer active")
			}
			err := e.queueAgentMessageLocked(child.ParentSessionID, contracts.QueueSubagentMessage, input.ForParent(id, child.Profile.ID))
			if err != nil {
				return model.ToolOutput{}, err
			}
			child.LastReport = input.Summary
			e.resumeAfterTaskLocked(child.ParentSessionID, run.Goal)
			return model.ToolOutput{Text: "Update queued for the coordinator. Continue your assignment."}, nil
		}
		target, ok := e.ownedSubagentLocked(id, input.To)
		if !ok || target.Archived {
			return model.ToolOutput{}, errors.New("subagent not found in this conversation")
		}
		active := e.runs[target.ID]
		if active == nil {
			out, err := e.resumeSubagentLocked(ctx, run, target, profiles, input)
			if err == nil {
				resumed = e.runs[target.ID].Subagent
			}
			return out, err
		}
		if active.Subagent == nil || active.Subagent.Closing || active.Subagent.ParentSessionID != id {
			return model.ToolOutput{}, errors.New("subagent is finishing and cannot receive messages")
		}
		select {
		case <-active.Stopping():
			return model.ToolOutput{}, errors.New("subagent is stopping")
		default:
		}
		if err := e.queueAgentMessageLocked(target.ID, contracts.QueueCoordinator, input.ForChild()); err != nil {
			return model.ToolOutput{}, err
		}
		return model.ToolOutput{Text: "Message queued for the subagent's next model request. Replies arrive automatically."}, nil
	}}
}

func (e *Host) ownedSubagentLocked(parentID, id string) (contracts.Session, bool) {
	index := e.state.SessionIndex(id)
	if index < 0 {
		return contracts.Session{}, false
	}
	child := e.state.Sessions[index]
	return child, child.ManagedExecution() && child.ParentSessionID == parentID
}

func (e *Host) queueAgentMessageLocked(id, source, text string) error {
	index := e.state.SessionIndex(id)
	if index < 0 || e.state.Sessions[index].Archived {
		return errors.New("recipient conversation is unavailable")
	}
	if err := e.journal.EnsureLoaded(id); err != nil {
		return err
	}
	// Each progress report has its own identity, independent of the final result.
	before := e.state.Queue
	e.state.Queue = append(before, contracts.QueuedMessage{
		ID: contracts.NewID("queue"), SessionID: id, Source: source,
		Delivery: contracts.DeliverySteer, Text: text, CreatedAt: time.Now(),
	})
	if err := e.persistLocked(id); err != nil {
		e.state.Queue = before
		return err
	}
	return nil
}

func (e *Host) resumeSubagentLocked(ctx context.Context, parent *sessions.Execution, target contracts.Session, profiles []contracts.SubagentProfile, input delegation.Message) (model.ToolOutput, error) {
	if target.LastOutcome != contracts.RunStatusCompleted {
		return model.ToolOutput{}, errors.New("only a successfully completed subagent can resume")
	}
	if e.queuedIndexLocked("subagent-result-"+target.ID, target.ParentSessionID) >= 0 {
		return model.ToolOutput{}, errors.New("review the pending subagent completion before assigning new work")
	}
	if e.availableSubagentSlotsLocked(parent) <= 0 {
		return model.ToolOutput{}, errors.New("no subagent slots available")
	}
	i := slices.IndexFunc(profiles, func(p contracts.SubagentProfile) bool { return p.ID == target.SubagentType && !p.Disabled })
	if i < 0 {
		return model.ToolOutput{}, errors.New("the subagent profile is unavailable")
	}
	profile := profiles[i]
	if profile.ModelError != "" && profile.ModelSource != contracts.SubagentModelSourceSettings {
		return model.ToolOutput{}, fmt.Errorf("subagent %s: %s", profile.ID, profile.ModelError)
	}
	block := e.subagentBlockLocked(target.ParentSessionID, target.ID)
	if block == nil {
		return model.ToolOutput{}, errors.New("subagent no longer belongs to this conversation history")
	}
	if err := e.journal.EnsureLoaded(target.ID); err != nil {
		return model.ToolOutput{}, err
	}
	selected := (delegation.Task{Profile: profile}).Selection(parent.Selection)
	target.ModelID, target.ReasoningLevel = selected.ModelID, selected.Reasoning
	transcript := e.journal.Transcripts[target.ID]
	before, previous := *transcript, *block
	transcript.Append(model.Message{Role: "user", Text: input.ForChild()})
	block.Status, block.Summary, block.ModelID, block.Background = "running", "", selected.ModelID, true
	e.journal.MarkDirty(target.ParentSessionID)
	child := delegation.NewChild(ctx, target.ParentSessionID, profile, true, parent.Providers, parent.Goal, parent.Hook)
	if err := e.startRunLocked(context.WithoutCancel(ctx), target, "", child); err != nil {
		*transcript, *block = before, previous
		e.evictIdleSessionsLocked()
		return model.ToolOutput{}, err
	}
	e.updateRunningSubagentsLocked(target.ParentSessionID)
	e.publishLocked(contracts.Event{Kind: contracts.EventSubagentStarted, SessionID: target.ParentSessionID})
	return model.ToolOutput{
		Text: "Subagent resumed in the background with its saved context. Completion will be reported automatically.",
		Data: map[string]any{"backgroundTaskId": target.ID},
	}, nil
}
