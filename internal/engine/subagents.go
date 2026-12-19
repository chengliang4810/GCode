package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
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
	parentBlockID   string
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

func (e *Engine) delegationTool(
	parentID string,
	run *activeRun,
	profiles []contracts.SubagentProfile,
) agent.Tool {
	types := make([]string, 0, len(profiles))
	var description strings.Builder
	description.WriteString("Delegate an independent task to a subagent with its own context. ")
	description.WriteString("Use the configured model unless the user explicitly directs this subagent to use a route or effort in the current message. " +
		"Pass that route or effort in the matching parameter; the host checks the user's request. Report any model or effort adjustment returned by the host. ")
	description.WriteString("Background execution returns a child session ID and sends a completion notification. ")
	description.WriteString("Do not poll or sleep waiting for a background child. Available types:\n")
	for _, profile := range profiles {
		if profile.Disabled {
			continue
		}
		types = append(types, profile.ID)
		encoded, _ := json.Marshal(struct{ ID, Name, Description string }{
			profile.ID, profile.Name, profile.Description,
		})
		description.Write(encoded)
		description.WriteByte('\n')
	}
	return delegationTool{
		definition: model.Tool{
			Name: "Agent", Description: description.String(),
			Parameters: map[string]any{
				"type": "object", "additionalProperties": false,
				"required": []string{"description", "prompt"},
				"properties": map[string]any{
					"description": map[string]any{"type": "string", "description": "Short task title"},
					"prompt": map[string]any{
						"type": "string", "description": "Complete task instructions; parent history is not shared",
					},
					"subagent_type":     map[string]any{"type": "string", "enum": types},
					"run_in_background": map[string]any{"type": "boolean", "description": "Run asynchronously when true; defaults to false. Prefer JSON booleans true/false without quotes. The host also accepts the exact strings \"true\" and \"false\"."},
					"model":             map[string]any{"type": "string", "description": "The provider/model ID explicitly requested by the user for this agent, or inherit."},
					"effort":            map[string]any{"type": "string", "enum": subagentEffortIDs, "description": "The reasoning level explicitly requested by the user for this agent."},
				},
			},
		},
		execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
			var args struct {
				Description string `json:"description"`
				Prompt      string `json:"prompt"`
				Type        string `json:"subagent_type"`
				Background  bool   `json:"run_in_background"`
				Model       string `json:"model"`
				Effort      string `json:"effort"`
			}
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&args); err != nil {
				return model.ToolOutput{}, err
			}
			if strings.TrimSpace(args.Prompt) == "" || strings.TrimSpace(args.Description) == "" {
				return model.ToolOutput{}, errors.New("a nonempty prompt and description are required")
			}
			if args.Type == "" {
				args.Type = "general-purpose"
			}
			var profile *contracts.SubagentProfile
			for _, candidate := range profiles {
				if candidate.ID == args.Type && !candidate.Disabled {
					profile = &candidate
					break
				}
			}
			if profile == nil {
				return model.ToolOutput{}, fmt.Errorf("subagent type %q is not configured", args.Type)
			}
			e.mu.Lock()
			intent, err := run.authorizedModelIntent(args.Model, args.Effort, profile.ID, profile.Name)
			if err != nil {
				e.mu.Unlock()
				return model.ToolOutput{}, err
			}
			selected := *profile
			if intent.target != "" {
				var base contracts.ModelSelection
				if profile.Model != nil {
					base = *profile.Model
				}
				value := overlaySubagentModel(base, intent.selection())
				selected.Model = &value
			}
			child, active, err := e.spawnSubagentLocked(
				ctx, parentID, run, selected, args.Description, args.Prompt, args.Background,
			)
			if err == nil {
				run.consumeModelIntent(intent)
			}
			e.mu.Unlock()
			if err != nil {
				return model.ToolOutput{}, err
			}
			e.waitSubagentStarted(active)
			if args.Background {
				return model.ToolOutput{Data: map[string]any{"backgroundTaskId": child.ID}, Text: fmt.Sprintf(
					"Background subagent started. child_session_id: %s\nCompletion will be delivered automatically.",
					child.ID,
				)}, nil
			}
			// Drain accepted child work even after cancellation; its completed
			// tools and terminal state must be recorded before the parent retires.
			<-active.done
			e.mu.Lock()
			defer e.mu.Unlock()
			return model.ToolOutput{Text: subagentResult(child.ID, active.output, active.err) + modelDecisionText(active.modelDecision)}, active.err
		},
	}
}

func (e *Engine) spawnSubagentLocked(
	ctx context.Context,
	parentID string,
	parentRun *activeRun,
	profile contracts.SubagentProfile,
	description string,
	prompt string,
	background bool,
) (contracts.Session, *activeRun, error) {
	if err := e.checkLocked(ctx); err != nil {
		return contracts.Session{}, nil, err
	}
	parentIndex := e.sessionIndex(parentID)
	if parentIndex < 0 || e.runs[parentID] != parentRun || parentRun.subagent != nil {
		return contracts.Session{}, nil, errors.New("parent execution is no longer available")
	}
	running := 0
	for _, run := range e.runs {
		if run.subagent != nil {
			running++
		}
	}
	limit := parentRun.general.SubagentConcurrencyLimit()
	if running >= limit {
		return contracts.Session{}, nil, fmt.Errorf("at most %d subagents can run at once", limit)
	}
	parent := e.state.Sessions[parentIndex]
	selectedModel, reasoning := contracts.SubagentInheritModel, ""
	if profile.Model != nil {
		selectedModel, reasoning = profile.Model.ModelID, profile.Model.Reasoning
	}
	// agent is a serial tool, so exactly one parent invocation is in flight.
	// Keep its stable call ID when replacing the generic row with a child link.
	var parentBlock *contracts.Block
	for i, message := range e.state.Messages[parentID] {
		if message.TurnID != parentRun.id {
			continue
		}
		for j, block := range message.Blocks {
			if block.Tool != nil && (block.Tool.Name == "Agent" || block.Tool.Name == "Skill") && block.Tool.Status == "running" {
				parentBlock = &e.state.Messages[parentID][i].Blocks[j]
			}
		}
	}
	if parentBlock == nil {
		return contracts.Session{}, nil, errors.New("parent agent invocation is missing")
	}
	blockID := parentBlock.ID
	priorBlock := *parentBlock
	childID, _, err := e.reserveSessionLocked(parent.StorageRootID)
	if err != nil {
		return contracts.Session{}, nil, err
	}
	now := time.Now()
	child := contracts.Session{
		ID: childID, StorageRootID: parent.StorageRootID, ParentSessionID: parentID, ParentRunID: parentRun.id, SubagentType: profile.ID, SideChat: true,
		Title: description, ProjectID: parent.ProjectID, DeviceID: parent.DeviceID,
		CWD: parent.CWD, Branch: parent.Branch, WorktreeID: parent.WorktreeID,
		ModelID: selectedModel, ReasoningLevel: reasoning,
		Status: contracts.Idle, CreatedAt: now, UpdatedAt: now,
	}
	execution := &subagentExecution{
		startHook: parentRun.hook, startContext: ctx, started: make(chan struct{}),
		parentSessionID: parentID, parentBlockID: blockID, profile: profile, background: background,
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
	parentBlock.Kind, parentBlock.Tool = "subagent", nil
	parentBlock.Subagent = &contracts.Subagent{
		ID: child.ID, SessionID: child.ID, Name: profile.Name, Task: description,
		Status: "running", Background: background, ModelID: child.ModelID, ReasoningLevel: child.ReasoningLevel,
	}
	parentIndex = e.sessionIndex(parentID)
	priorCount := e.state.Sessions[parentIndex].RunningSubagents
	e.state.Sessions[parentIndex].RunningSubagents++
	if background {
		ctx = context.WithoutCancel(ctx)
	}
	if err = e.startRunLocked(ctx, child, "", execution); err != nil {
		*parentBlock = priorBlock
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
	decision := startedRun.modelDecision
	parentBlock.Subagent.ModelDecision = &decision
	parentBlock.Subagent.ModelID = decision.ActualModel
	parentBlock.Subagent.ReasoningLevel = model.ReasoningLabel(decision.ActualEffort)
	e.updateRunningSubagentsLocked(parentID)
	e.publishLocked(contracts.Event{Kind: "subagent.started", SessionID: parentID})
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
			if block.ID == child.parentBlockID && block.Subagent != nil {
				block.Subagent.Status = status
				block.Subagent.Summary = summary
				decision := run.modelDecision
				block.Subagent.ModelDecision = &decision
				if decision.ActualModel != "" {
					block.Subagent.ModelID = decision.ActualModel
					block.Subagent.ReasoningLevel = model.ReasoningLabel(decision.ActualEffort)
				}
			}
		}
	}
	e.updateRunningSubagentsLocked(child.parentSessionID)
	if child.background {
		e.enqueueTaskResultLocked(child.parentSessionID, run.goal, "subagent", session.ID, "Background subagent result:\n"+subagentResult(session.ID, summary, runErr)+modelDecisionText(run.modelDecision))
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
