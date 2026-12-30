package host

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	sessions "gcode/internal/session"
	"gcode/internal/session/delegation"
	"maps"
	"slices"
	"strings"
)

func (e *Host) delegationTool(parentID string, run *sessions.Execution, profiles []contracts.SubagentProfile) agent.Tool {
	return sessionTool{definition: delegation.Definition(profiles), execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
		batch, err := delegation.Parse(raw, profiles)
		if err != nil {
			return model.ToolOutput{}, err
		}
		return e.delegate(ctx, parentID, run, batch)
	}}
}

func (e *Host) delegate(ctx context.Context, parentID string, parent *sessions.Execution, batch delegation.Batch) (model.ToolOutput, error) {
	for _, task := range batch.Tasks {
		if task.Profile.ModelError != "" && task.Profile.ModelSource != contracts.SubagentModelSourceSettings {
			return model.ToolOutput{}, fmt.Errorf("subagent %s: %s", task.Profile.ID, task.Profile.ModelError)
		}
		selection := task.Selection(parent.Selection)
		if _, err := concreteTarget(parent.Providers, selection.ModelID, selection.Reasoning); err != nil {
			return model.ToolOutput{}, fmt.Errorf("subagent %s: %w", task.Profile.ID, err)
		}
	}
	type child struct {
		id  string
		run *sessions.Execution
	}
	children := make([]child, len(batch.Tasks))
	results := make([]string, len(children))
	next := 0
	for next < len(children) {
		e.mu.Lock()
		slots := e.availableSubagentSlotsLocked(parent)
		count := min(slots, len(children)-next)
		if count <= 0 || (batch.Background && count < len(children)) {
			e.mu.Unlock()
			return model.ToolOutput{Text: strings.Join(results[:next], "\n")}, fmt.Errorf("only %d subagent slots available; submit fewer tasks", max(slots, 0))
		}
		end := next + count
		for i := next; i < end; i++ {
			task := batch.Tasks[i]
			session, active, err := e.spawnSubagentLocked(ctx, parentID, parent, task, batch.Background, len(children) > 1)
			if err != nil {
				if len(children) == 1 {
					e.mu.Unlock()
					return model.ToolOutput{}, err
				}
				results[i] = fmt.Sprintf("Task %d (%s) failed to start: %v", i+1, task.Profile.ID, err)
				continue
			}
			children[i] = child{session.ID, active}
		}
		e.mu.Unlock()
		for i := next; i < end; i++ {
			c := children[i]
			if c.run == nil {
				continue
			}
			if batch.Background {
				c.run.Subagent.WaitStarted()
				results[i] = fmt.Sprintf("Background subagent started. child_session_id: %s", c.id)
				continue
			}
			err := c.run.Wait()
			results[i] = subagentResult(c.id, c.run.Output, err)
			if len(children) == 1 && err != nil {
				return model.ToolOutput{Text: results[i]}, err
			}
		}
		if err := ctx.Err(); err != nil {
			return model.ToolOutput{}, err
		}
		next = end
	}
	out := model.ToolOutput{Text: strings.Join(results, "\n\n")}
	if batch.Background {
		out.Text += "\nCompletion will be delivered automatically. Do not duplicate the work, poll or sleep. End the turn if waiting."
		if len(children) == 1 {
			out.Data = map[string]any{"backgroundTaskId": children[0].id}
		}
	}
	return out, nil
}

func (e *Host) availableSubagentSlotsLocked(parent *sessions.Execution) int {
	slots := parent.General.SubagentConcurrencyLimit()
	for _, run := range e.runs {
		if run.Subagent != nil {
			slots--
		}
	}
	return slots
}

func (e *Host) spawnSubagentLocked(
	ctx context.Context,
	parentID string,
	parentRun *sessions.Execution,
	task delegation.Task, background, parallel bool,
) (contracts.Session, *sessions.Execution, error) {
	if err := e.checkLocked(ctx); err != nil {
		return contracts.Session{}, nil, err
	}
	parentIndex := e.state.SessionIndex(parentID)
	if parentIndex < 0 || e.runs[parentID] != parentRun || parentRun.Subagent != nil {
		return contracts.Session{}, nil, errors.New("parent execution is no longer available")
	}
	parent := e.state.Sessions[parentIndex]
	profile, prompt := task.Profile, task.Prompt
	selected := task.Selection(parentRun.Selection)
	var parentMessage *contracts.Message
	var at int
	for i := range e.state.Messages[parentID] {
		msg := &e.state.Messages[parentID][i]
		if msg.TurnID != parentRun.ID {
			continue
		}
		for j, b := range msg.Blocks {
			if b.Tool != nil && (b.Tool.Name == "subagent" || b.Tool.Name == "skill") && b.Tool.Status == "running" {
				parentMessage, at = msg, j
			}
		}
	}
	if parentMessage == nil {
		return contracts.Session{}, nil, errors.New("parent subagent invocation is missing")
	}
	priorBlocks := parentMessage.Blocks
	blockID := priorBlocks[at].ID
	if parallel {
		blockID = contracts.NewID("block")
	}
	child := contracts.Session{
		StorageRootID: parent.StorageRootID, ParentSessionID: parentID, ParentRunID: parentRun.ID, SubagentType: profile.ID, SideChat: true,
		TitlePlaceholder: true, ProjectID: parent.ProjectID, DeviceID: parent.DeviceID,
		CWD: parent.CWD, Branch: parent.Branch, WorktreeID: parent.WorktreeID,
		ModelID: selected.ModelID, ReasoningLevel: selected.Reasoning,
	}
	child.SetInitialTitle(strings.Join(strings.Fields(prompt), " "))
	priorDirty := maps.Clone(e.journal.Dirty)
	child, err := e.journal.Begin(child)
	if err != nil {
		return contracts.Session{}, nil, err
	}
	execution := delegation.NewChild(ctx, parentID, profile, background, parentRun.Providers, parentRun.Goal, parentRun.Hook)
	e.journal.MarkDirty(parentID)
	e.journal.Transcripts[child.ID].Prompt.CacheRoot = cmp.Or(e.journal.Transcripts[parentID].Prompt.CacheRoot, parentID)
	e.journal.Transcripts[child.ID].Append(model.Message{Role: "user", Text: prompt})
	e.journal.AppendMessage(contracts.SendMessage{SessionID: child.ID, Text: prompt}.UserMessage(contracts.NewID("message"), child.CreatedAt))
	block := contracts.Block{ID: blockID, Kind: "subagent", Subagent: &contracts.Subagent{
		ID: child.ID, SessionID: child.ID, Name: profile.Name, Task: child.Title,
		Status: "running", Background: background, ModelID: child.ModelID,
	}}
	if parallel {
		parentMessage.Blocks = append(priorBlocks, block)
	} else {
		parentMessage.Blocks = slices.Clone(priorBlocks)
		parentMessage.Blocks[at] = block
	}
	parentIndex = e.state.SessionIndex(parentID)
	priorCount := e.state.Sessions[parentIndex].RunningSubagents
	e.state.Sessions[parentIndex].RunningSubagents++
	if background {
		ctx = context.WithoutCancel(ctx)
	}
	if err = e.startRunLocked(ctx, child, "", execution); err != nil {
		parentMessage.Blocks = priorBlocks
		e.state.Sessions = e.state.Sessions[1:]
		e.state.Sessions[e.state.SessionIndex(parentID)].RunningSubagents = priorCount
		delete(e.state.Messages, child.ID)
		delete(e.journal.Transcripts, child.ID)
		delete(e.journal.Records, child.ID)
		e.journal.Dirty = priorDirty
		e.journal.ReleaseEmpty(child)
		return contracts.Session{}, nil, err
	}
	startedRun := e.runs[child.ID]
	block.Subagent.ModelID = startedRun.Selection.ModelID
	e.updateRunningSubagentsLocked(parentID)
	e.publishLocked(contracts.Event{Kind: contracts.EventSubagentStarted, SessionID: parentID})
	return child, startedRun, nil
}

func subagentResult(sessionID, reply string, err error) string {
	status := "completed"
	if err != nil {
		status = "failed"
		reply = err.Error()
		if errors.Is(err, context.Canceled) {
			status = "interrupted"
		}
	}
	return fmt.Sprintf("child_session_id: %s\nstatus: %s\n%s", sessionID, status, reply)
}

func (e *Host) updateRunningSubagentsLocked(parentID string) {
	if index := e.state.SessionIndex(parentID); index >= 0 {
		e.state.Sessions[index].RunningSubagents = 0
		for _, run := range e.runs {
			if run.Subagent != nil && run.Subagent.ParentSessionID == parentID {
				e.state.Sessions[index].RunningSubagents++
			}
		}
	}
}

func (e *Host) finishSubagentLocked(session contracts.Session, run *sessions.Execution, runErr error) {
	child := run.Subagent
	e.journal.MarkDirty(child.ParentSessionID)
	status, summary := "completed", run.Output
	if runErr != nil {
		status, summary = "failed", runErr.Error()
		if errors.Is(runErr, context.Canceled) {
			status = "interrupted"
		}
	}
	if block := e.subagentBlockLocked(child.ParentSessionID, session.ID); block != nil {
		block.Status, block.Summary = status, summary
	}
	e.updateRunningSubagentsLocked(child.ParentSessionID)
	if child.Background {
		e.enqueueTaskResultLocked(child.ParentSessionID, run.Goal, "subagent", session.ID, "Background subagent result:\n"+subagentResult(session.ID, summary, runErr))
	}
}

func (e *Host) subagentBlockLocked(parentID, childID string) *contracts.Subagent {
	for _, message := range e.state.Messages[parentID] {
		for _, block := range message.Blocks {
			if block.Subagent != nil && block.Subagent.SessionID == childID {
				return block.Subagent
			}
		}
	}
	return nil
}
