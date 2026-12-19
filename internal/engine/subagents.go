package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/delegation"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

func enabledSubagentProfiles(profiles []contracts.SubagentProfile) []contracts.SubagentProfile {
	return contracts.EnabledSubagentProfiles(profiles)
}

func filterSubagentTools(tools []agent.Tool, profile contracts.SubagentProfile) []agent.Tool {
	if len(profile.Tools) == 0 {
		return slices.DeleteFunc(tools, func(tool agent.Tool) bool {
			return deniedSubagentTool(profile.DisallowedTools, tool.Definition().Name)
		})
	}
	return slices.DeleteFunc(tools, func(tool agent.Tool) bool {
		name := tool.Definition().Name
		return !matchesSubagentTool(profile.Tools, name) || deniedSubagentTool(profile.DisallowedTools, name)
	})
}

func matchesSubagentTool(patterns []string, name string) bool {
	for _, pattern := range patterns {
		if match, _ := filepath.Match(pattern, name); match {
			return true
		}
	}
	return false
}

func deniedSubagentTool(patterns []string, name string) bool {
	for _, pattern := range patterns {
		// Never broaden access by dropping an argument-constrained denial.
		if i := strings.IndexByte(pattern, '('); i >= 0 {
			pattern = pattern[:i]
		}
		if match, _ := filepath.Match(pattern, name); match {
			return true
		}
	}
	return false
}

type subagentExecution struct {
	startHook       func(context.Context, agent.HookInput) (agent.HookResult, error)
	startContext    context.Context
	started         chan struct{}
	startSignal     sync.Once
	parentSessionID string
	profile         contracts.SubagentProfile
	background      bool
	providers       []model.Provider
	goal            goalScope
}

type delegationTool struct {
	definition model.Tool
	execute    func(context.Context, json.RawMessage) (model.ToolOutput, error)
}

func (t delegationTool) Definition() model.Tool { return t.definition }
func (t delegationTool) Concurrent() bool       { return false }
func (t delegationTool) Execute(
	ctx context.Context,
	_ string,
	args json.RawMessage,
) (model.ToolOutput, error) {
	return t.execute(ctx, args)
}

func (e *Engine) delegationTool(parentID string, run *activeRun, profiles []contracts.SubagentProfile) agent.Tool {
	return delegationTool{definition: delegation.Definition(profiles), execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
		batch, err := delegation.Parse(raw, profiles)
		if err != nil {
			return model.ToolOutput{}, err
		}
		return e.delegate(ctx, parentID, run, batch)
	}}
}

func (e *Engine) delegate(ctx context.Context, parentID string, parent *activeRun, batch delegation.Batch) (model.ToolOutput, error) {
	for _, task := range batch.Tasks {
		if task.Profile.ModelError != "" && task.Profile.ModelSource != contracts.SubagentModelSourceSettings {
			return model.ToolOutput{}, fmt.Errorf("subagent %s: %s", task.Profile.ID, task.Profile.ModelError)
		}
		selection := task.Selection(parent.selection)
		if _, err := concreteTarget(parent.providers, selection.ModelID, selection.Reasoning); err != nil {
			return model.ToolOutput{}, fmt.Errorf("subagent %s: %w", task.Profile.ID, err)
		}
	}
	type child struct {
		id  string
		run *activeRun
	}
	children := make([]child, len(batch.Tasks))
	results := make([]string, len(children))
	next := 0
	for next < len(children) {
		e.mu.Lock()
		slots := parent.general.SubagentConcurrencyLimit()
		for _, run := range e.runs {
			if run.subagent != nil {
				slots--
			}
		}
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
				e.waitSubagentStarted(c.run)
				results[i] = fmt.Sprintf("Background subagent started. child_session_id: %s", c.id)
				continue
			}
			<-c.run.done
			results[i] = subagentResult(c.id, c.run.output, c.run.err)
			if len(children) == 1 && c.run.err != nil {
				return model.ToolOutput{Text: results[i]}, c.run.err
			}
		}
		if err := ctx.Err(); err != nil {
			return model.ToolOutput{}, err
		}
		next = end
	}
	out := model.ToolOutput{Text: strings.Join(results, "\n\n")}
	if batch.Background {
		out.Text += "\nCompletion will be delivered automatically. End the turn if waiting."
		if len(children) == 1 {
			out.Data = map[string]any{"backgroundTaskId": children[0].id}
		}
	}
	return out, nil
}

func (e *Engine) spawnSubagentLocked(
	ctx context.Context,
	parentID string,
	parentRun *activeRun,
	task delegation.Task, background, parallel bool,
) (contracts.Session, *activeRun, error) {
	if err := e.checkLocked(ctx); err != nil {
		return contracts.Session{}, nil, err
	}
	parentIndex := e.sessionIndex(parentID)
	if parentIndex < 0 || e.runs[parentID] != parentRun || parentRun.subagent != nil {
		return contracts.Session{}, nil, errors.New("parent execution is no longer available")
	}
	parent := e.state.Sessions[parentIndex]
	profile, prompt := task.Profile, task.Prompt
	selected := task.Selection(parentRun.selection)
	var parentMessage *contracts.Message
	var at int
	for i := range e.state.Messages[parentID] {
		msg := &e.state.Messages[parentID][i]
		if msg.TurnID != parentRun.id {
			continue
		}
		for j, b := range msg.Blocks {
			if b.Tool != nil && b.Tool.Name == "subagent" && b.Tool.Status == "running" {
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
		blockID = id("block")
	}
	childID, _, err := e.reserveSessionLocked(parent.StorageRootID)
	if err != nil {
		return contracts.Session{}, nil, err
	}
	now := time.Now()
	child := contracts.Session{
		ID: childID, StorageRootID: parent.StorageRootID, ParentSessionID: parentID, ParentRunID: parentRun.id, SubagentType: profile.ID, SideChat: true, PlanMode: parent.PlanMode,
		TitlePlaceholder: true, ProjectID: parent.ProjectID, DeviceID: parent.DeviceID,
		CWD: parent.CWD, Branch: parent.Branch, WorktreeID: parent.WorktreeID,
		ModelID: selected.ModelID, ReasoningLevel: selected.Reasoning,
		Status: contracts.Idle, CreatedAt: now, UpdatedAt: now,
	}
	child.SetInitialTitle(strings.Join(strings.Fields(prompt), " "))
	execution := &subagentExecution{
		startHook: parentRun.hook, startContext: ctx, started: make(chan struct{}),
		parentSessionID: parentID, profile: profile, background: background,
		providers: parentRun.providers,
		goal:      parentRun.goal,
	}
	priorDirty := maps.Clone(e.sessionDirty)
	e.state.Sessions = append([]contracts.Session{child}, e.state.Sessions...)
	e.loadedSessions[child.ID] = true
	e.markSessionDirtyLocked(child.ID, parentID)
	e.history[child.ID] = []model.Message{{Role: "user", Text: prompt}}
	e.context[child.ID] = model.CloneMessages(e.history[child.ID])
	e.appendUserLocked(child.ID, prompt)
	block := contracts.Block{ID: blockID, Kind: "subagent", Subagent: &contracts.Subagent{
		ID: child.ID, SessionID: child.ID, Name: profile.Name, Task: child.Title,
		Status: "running", Background: background, ModelID: child.ModelID, ReasoningLevel: child.ReasoningLevel,
	}}
	if parallel {
		parentMessage.Blocks = append(priorBlocks, block)
	} else {
		parentMessage.Blocks = slices.Clone(priorBlocks)
		parentMessage.Blocks[at] = block
	}
	parentIndex = e.sessionIndex(parentID)
	priorCount := e.state.Sessions[parentIndex].RunningSubagents
	e.state.Sessions[parentIndex].RunningSubagents++
	if background {
		ctx = context.WithoutCancel(ctx)
	}
	if err = e.startRunLocked(ctx, child, "", execution); err != nil {
		parentMessage.Blocks = priorBlocks
		e.state.Sessions = e.state.Sessions[1:]
		e.state.Sessions[e.sessionIndex(parentID)].RunningSubagents = priorCount
		delete(e.history, child.ID)
		delete(e.context, child.ID)
		delete(e.state.Messages, child.ID)
		delete(e.loadedSessions, child.ID)
		delete(e.sessionRecords, child.ID)
		e.sessionDirty = priorDirty
		e.releaseEmptySessionDirectories(child)
		return contracts.Session{}, nil, err
	}
	startedRun := e.runs[child.ID]
	block.Subagent.ModelID = startedRun.selection.ModelID
	block.Subagent.ReasoningLevel = startedRun.selection.Reasoning
	e.updateRunningSubagentsLocked(parentID)
	e.publishLocked(contracts.Event{Kind: contracts.EventSubagentStarted, SessionID: parentID})
	return child, startedRun, nil
}

func finalReply(history []model.Message) string {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == "assistant" && len(history[i].Calls) == 0 && history[i].Text != "" {
			return history[i].Text
		}
	}
	return ""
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

func (e *Engine) updateRunningSubagentsLocked(parentID string) {
	if index := e.sessionIndex(parentID); index >= 0 {
		e.state.Sessions[index].RunningSubagents = 0
		for _, run := range e.runs {
			if run.subagent != nil && run.subagent.parentSessionID == parentID {
				e.state.Sessions[index].RunningSubagents++
			}
		}
	}
}

func (e *Engine) finishSubagentLocked(session contracts.Session, run *activeRun, runErr error) {
	child := run.subagent
	e.markSessionDirtyLocked(child.parentSessionID)
	status, summary := "completed", run.output
	if runErr != nil {
		status, summary = "failed", runErr.Error()
		if errors.Is(runErr, context.Canceled) {
			status = "interrupted"
		}
	}
	for i := range e.state.Messages[child.parentSessionID] {
		for j := range e.state.Messages[child.parentSessionID][i].Blocks {
			block := &e.state.Messages[child.parentSessionID][i].Blocks[j]
			if block.Subagent != nil && block.Subagent.SessionID == session.ID {
				block.Subagent.Status = status
				block.Subagent.Summary = summary

			}
		}
	}
	e.updateRunningSubagentsLocked(child.parentSessionID)
	if child.background {
		e.enqueueTaskResultLocked(child.parentSessionID, run.goal, "subagent", session.ID, "Background subagent result:\n"+subagentResult(session.ID, summary, runErr))
	}
}

func globalAgentsDirectory(configRoot string) string {
	if configRoot == "" {
		return ""
	}
	return filepath.Join(configRoot, "agents")
}

func discoverGlobalAgents(configRoot string) ([]contracts.GlobalResource, error) {
	return discoverGlobalMarkdownResources(globalAgentsDirectory(configRoot))
}
