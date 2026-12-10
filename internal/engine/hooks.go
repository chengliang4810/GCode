package engine

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func (e *Engine) runHookRunner(session contracts.Session, run *activeRun, rules []contracts.HookRule, runtimeOptions ...hookRuntimeOptions) (*agent.HookRunner, func(context.Context, agent.HookInput) (agent.HookResult, error)) {
	options := hookRuntimeOptions{}
	if len(runtimeOptions) > 0 {
		options = runtimeOptions[len(runtimeOptions)-1]
	}
	options.Tools = slices.Clone(options.Tools)
	options.Warnings = slices.Clone(options.Warnings)
	processEnv, processEnvErr := e.processEnvironment(session.StorageRootID, session.ID)
	var redactionsMu sync.Mutex
	redactions := map[string]func(string) string{}
	redactAll := func(text string) string {
		text = e.redactHookText(contracts.HookRule{}, text)
		redactionsMu.Lock()
		current := make([]func(string) string, 0, len(redactions))
		for _, redact := range redactions {
			current = append(current, redact)
		}
		redactionsMu.Unlock()
		for _, redact := range current {
			text = redact(text)
		}
		return text
	}
	// Approval memory is host memory, never session data: the request path needs
	// this host's scope and the owning session to record and reuse a grant.
	approvalScope := e.hookPermissionApprovalScope()
	permissionOptions := options
	permissionOptions.Approvals = &e.hookApprovals
	permissionOptions.ApprovalScope = approvalScope
	permissionOptions.SessionID = session.ID
	permissionOptions.PermissionRedact = redactAll
	if run.goal.id != "" && run.subagent == nil {
		policy, _ := json.Marshal(rules)
		policyID := contentDigest(string(policy))
		permissionOptions.DeferPermission = func(ctx context.Context, input agent.HookInput, reason string, page contracts.QuestionPage) (bool, error) {
			key := contentDigest(policyID + "\x00" + goalEffectSignature(input.CWD, input.ToolName, input.ToolInput) + "\x00" + reason)
			return e.goalPermission(ctx, run, key, page)
		}
	}
	runner := agent.NewHookRunner(rules, func(execution agent.HookExecution) error {
		redact := e.hookTextRedactor(execution.Rule)
		redactionsMu.Lock()
		redactions[execution.Rule.ID] = redact
		redactionsMu.Unlock()
		record := hookExecutionRecord(execution, redact)
		title := redact(execution.Result.SessionTitle)
		if execution.Input.Event == contracts.HookSessionStart && !slices.Contains([]string{"startup", "resume", "fork"}, execution.Input.Source) {
			title = ""
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		defer e.evictIdleSessionsLocked()
		if e.sessionIndex(session.ID) < 0 {
			// The session may have been deleted while the asynchronous hook was
			// still running. Its late result has no owner and must be dropped.
			return nil
		}
		// An asynchronous hook may finish after the run has settled and the
		// conversation body has been evicted. Load the committed body before
		// appending the completion record so a later queue update cannot replace
		// it with the older disk snapshot.
		if err := e.ensureSessionDataLocked(session.ID); err != nil {
			return err
		}
		goalCleared := false
		if !execution.Rule.Async && !execution.Rule.AsyncRewake && execution.Input.Event == contracts.HookUserPromptSubmit &&
			(execution.Result.Deny || execution.Result.Continue != nil && !*execution.Result.Continue) {
			goalCleared = e.rejectHookInputLocked(session.ID, execution.Input.UserInputID, run)
		}
		if title != "" {
			if index := e.sessionIndex(session.ID); index >= 0 {
				e.state.Sessions[index].Title = title
			}
		}
		message := contracts.Message{
			ID: id("message"), SessionID: session.ID, TurnID: run.id,
			Role: "assistant", CreatedAt: time.Now(),
			Blocks: []contracts.Block{{ID: id("block"), Kind: "hook", Hook: &record}},
		}
		e.state.Messages[session.ID] = append(e.state.Messages[session.ID], message)
		if err := e.persistLocked(session.ID); err != nil {
			return err
		}
		if title != "" {
			e.publishLocked(contracts.Event{Kind: "session.updated", SessionID: session.ID})
		}
		if goalCleared {
			e.publishLocked(contracts.Event{Kind: "goal.changed", SessionID: session.ID, RunID: run.id})
		}
		failure := ""
		if execution.Err != nil {
			failure = redact(execution.Err.Error())
		}
		e.publishLocked(contracts.Event{
			Kind: "hook.finished", SessionID: session.ID, RunID: run.id, Message: &message,
			PluginID: execution.Rule.PluginID, ComponentID: execution.Rule.ID, ResourceID: execution.Rule.ID,
			Text: redact(execution.Output), Error: failure, ExitCode: record.ExitCode,
		})
		return nil
	}, agent.WithHookEvaluator(hookRuntimeEvaluator(options, session)), agent.WithHookOnceState(options.OnceState),
		agent.WithHookRuleFilter(func(rule contracts.HookRule) bool {
			if rule.PluginID == "" || !strings.HasPrefix(rule.ID, rule.PluginID+"/hooks/") {
				return true
			}
			return e.pluginComponentAvailable(rule.ID) && e.pluginComponentAvailable(rule.PluginOwnerID) &&
				e.pluginComponentAvailable(rule.PluginMCPID)
		}),
		agent.WithHookBackgroundContext(e.background), agent.WithHookBackgroundTracker(e),
		agent.WithHookPermissionRequest(func(ctx context.Context, input agent.HookInput, reason string) (bool, error) {
			if !e.hookPermissionSessionUsable(session.ID) {
				// A deleted or archived conversation keeps no approval memory and
				// cannot answer a permission question, so it fails closed.
				return false, nil
			}
			e.pruneHookPermissionApprovals(approvalScope)
			return hookRuntimePermission(permissionOptions)(ctx, input, reason)
		}),
		agent.WithHookAsyncResult(func(_ context.Context, execution agent.HookExecution) error {
			return e.queueHookResult(session.ID, execution, false)
		}),
		agent.WithHookRewake(func(_ context.Context, execution agent.HookExecution) error {
			return e.queueHookResult(session.ID, execution, true)
		}))
	invoke := func(ctx context.Context, input agent.HookInput) (agent.HookResult, error) {
		if processEnvErr != nil {
			return agent.HookResult{}, processEnvErr
		}
		input.SessionID, input.RunID, input.CWD = session.ID, run.id, session.CWD
		input.EnvFile = options.EnvFile
		input.Environment = processEnv
		if input.SubagentType == "" {
			input.SubagentType = session.SubagentType
		}
		input.PermissionMode = "bypassPermissions"
		if input.Event == contracts.HookSessionStart {
			_, input.Model, _ = strings.Cut(run.selection.ModelID, "/")
		}
		if run.selection.Reasoning != "" {
			input.Effort = &agent.HookEffort{Level: run.selection.Reasoning}
		}
		if run.subagent != nil {
			input.ParentSessionID = run.subagent.parentSessionID
			if input.Event == contracts.HookStop {
				input.Event = contracts.HookSubagentStop
			}
		}
		if run.subagent != nil {
			input.AgentID = session.ID
		}
		hasEvent := runner.MatchesInput(input)
		if !hasEvent && input.Event != contracts.HookPermissionRequest {
			return agent.HookResult{}, nil
		}
		if hasEvent {
			transcriptSession := session.ID
			if run.subagent != nil && (input.Event == contracts.HookSubagentStart || input.Event == contracts.HookSubagentStop) {
				transcriptSession = run.subagent.parentSessionID
				input.SessionID = transcriptSession
			}
			path, err := e.writeHookTranscript(transcriptSession)
			if err != nil {
				return agent.HookResult{}, err
			}
			input.TranscriptPath = path
			if input.Event == contracts.HookSubagentStop {
				childPath, err := e.writeHookTranscript(session.ID)
				if err != nil {
					return agent.HookResult{}, err
				}
				input.AgentTranscriptPath = childPath
			}
		}
		result, err := e.runTeamHook(ctx, session, input, runner.Run)
		result = e.redactHookResult(contracts.HookRule{}, result)
		redactionsMu.Lock()
		currentRedactions := make([]func(string) string, 0, len(redactions))
		for _, redact := range redactions {
			currentRedactions = append(currentRedactions, redact)
		}
		redactionsMu.Unlock()
		for _, redact := range currentRedactions {
			result = redactHookResultWith(result, redact)
		}
		return result, err
	}
	return runner, invoke
}

func unsupportedHookOutputs(result agent.HookResult) []string {
	var fields []string
	if result.UpdatedPermissions != nil {
		fields = append(fields, "updatedPermissions")
	}
	if result.InitialUserMessage != "" {
		fields = append(fields, "initialUserMessage")
	}
	if result.WatchPaths != nil {
		fields = append(fields, "watchPaths")
	}
	if result.ReloadSkills {
		fields = append(fields, "reloadSkills")
	}
	if result.Retry {
		fields = append(fields, "retry")
	}
	if result.WorktreePath != "" {
		fields = append(fields, "worktreePath")
	}
	if result.Action != "" || result.Content != nil {
		fields = append(fields, "elicitation action/content")
	}
	if result.TerminalSequence != "" {
		fields = append(fields, "terminalSequence")
	}
	return fields
}
func (e *Engine) rejectHookInputLocked(sessionID, inputID string, run *activeRun) bool {
	if inputID == "" {
		return false
	}
	e.history[sessionID] = slices.DeleteFunc(e.history[sessionID], func(message model.Message) bool {
		return slices.Contains(message.InputIDs, inputID)
	})
	// Rebuild after rejection so compacted context cannot retain denied input.
	e.context[sessionID] = model.CloneMessages(e.history[sessionID])
	delete(e.contextMemories, sessionID)
	delete(run.pending, inputID)
	if goal := e.goalLocked(run.goal); goal != nil {
		if goal.InitialInputID == inputID {
			e.state.Sessions[e.sessionIndex(sessionID)].Goal = nil
			return true
		}
		run.rejectedGoalInput = true
	}
	return false
}

// BackgroundStarted and BackgroundFinished count running asynchronous hooks so
// shutdown can join them.
func (e *Engine) BackgroundStarted()  { e.hookBackground.Add(1) }
func (e *Engine) BackgroundFinished() { e.hookBackground.Done() }

// hookPermissionApprovalScope identifies this host's in-memory approval memory,
// so two hosts in one process (tests, a second data directory) cannot inherit
// each other's session grants.
func (e *Engine) hookPermissionApprovalScope() string { return e.storage.Directory() }

// hookPermissionSessionUsable reports whether a session may still answer for or
// reuse an approval. Deletion drops per-session hook state directly in
// commands.go, which this change does not touch, so the request path checks
// liveness instead and fails closed.
func (e *Engine) hookPermissionSessionUsable(sessionID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	index := e.sessionIndex(sessionID)
	return index >= 0 && !e.state.Sessions[index].Archived
}

// pruneHookPermissionApprovals drops the records of sessions that no longer
// exist or are archived. It runs on the request path for the same reason as the
// liveness check above: no in-memory grant may outlive its conversation.
func (e *Engine) pruneHookPermissionApprovals(scope string) {
	e.mu.Lock()
	alive := make([]string, 0, len(e.state.Sessions))
	for _, session := range e.state.Sessions {
		if !session.Archived {
			alive = append(alive, session.ID)
		}
	}
	e.mu.Unlock()
	e.hookApprovals.retain(scope, alive)
}
