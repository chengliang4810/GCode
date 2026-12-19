package engine

import (
	"context"
	"slices"
	"strings"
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
	// Background handlers may outlive this session's model and MCP connections.
	redact := func(s string) string { return s }
	if len(rules) != 0 {
		redact, _ = e.hookTextRedactorState(session.ID, rules)
	}
	queue := func(execution agent.HookExecution, wakeIdle bool) error {
		execution.Result = redactHookResultWith(execution.Result, redact)
		execution.Stderr = redact(execution.Stderr)
		return e.queueHookResult(session.ID, execution, wakeIdle)
	}
	runner := agent.NewHookRunner(rules, func(execution agent.HookExecution) error {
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
		goalCleared, queueChanged := false, false
		if !execution.Rule.Async && !execution.Rule.AsyncRewake && execution.Input.Event == contracts.HookUserPromptSubmit &&
			(execution.Result.Deny || execution.Result.Continue != nil && !*execution.Result.Continue) {
			goalCleared, queueChanged = e.rejectHookInputLocked(session.ID, execution.Input.UserInputID, run)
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
			e.publishLocked(contracts.Event{Kind: contracts.EventSessionUpdated, SessionID: session.ID})
		}
		if queueChanged {
			e.publishLocked(contracts.Event{Kind: contracts.EventQueueChanged, SessionID: session.ID, RunID: run.id})
		}
		if goalCleared {
			e.publishLocked(contracts.Event{Kind: contracts.EventGoalChanged, SessionID: session.ID, RunID: run.id})
		}
		failure := ""
		if execution.Err != nil {
			failure = redact(execution.Err.Error())
		}
		e.publishLocked(contracts.Event{
			Kind: contracts.EventHookFinished, SessionID: session.ID, RunID: run.id, Message: &message,
			ResourceID: execution.Rule.ID,
			Text:       redact(execution.Output), Error: failure, ExitCode: record.ExitCode,
		})
		return nil
	}, agent.WithHookEvaluator(hookRuntimeEvaluator(options, session)), agent.WithHookOnceState(options.OnceState),
		agent.WithHookBackgroundContext(e.background), agent.WithHookBackgroundTracker(e),
		agent.WithHookAsyncResult(func(_ context.Context, execution agent.HookExecution) error {
			return queue(execution, false)
		}),
		agent.WithHookRewake(func(_ context.Context, execution agent.HookExecution) error {
			return queue(execution, true)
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
			input.AgentID = session.ID
			if input.Event == contracts.HookStop {
				input.Event = contracts.HookSubagentStop
			}
		}
		if !runner.MatchesInput(input) {
			return agent.HookResult{}, nil
		}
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
		result, err := runner.Run(ctx, input)
		return redactHookResultWith(result, redact), err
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
	if result.ReloadSkills {
		fields = append(fields, "reloadSkills")
	}
	if result.TerminalSequence != "" {
		fields = append(fields, "terminalSequence")
	}
	return fields
}

func (e *Engine) rejectHookInputLocked(sessionID, inputID string, run *activeRun) (goalCleared, queueChanged bool) {
	if inputID == "" {
		return false, false
	}
	if i := e.queuedIndexLocked(inputID, sessionID); i >= 0 {
		e.state.Queue = slices.Delete(e.state.Queue, i, i+1)
		return false, true
	}
	withoutInput := func(history []model.Message) []model.Message {
		if index := slices.IndexFunc(history, func(m model.Message) bool { return slices.Contains(m.InputIDs, inputID) }); index >= 0 {
			return slices.Delete(slices.Clone(history), index, index+1)
		}
		return history
	}
	e.history[sessionID] = withoutInput(e.history[sessionID])
	e.context[sessionID] = withoutInput(e.context[sessionID])
	run.sideChatHistory = withoutInput(run.sideChatHistory)
	run.sideChatContext = withoutInput(run.sideChatContext)
	if goal := e.goalLocked(run.goal); goal != nil && goal.InitialInputID == inputID {
		e.state.Sessions[e.sessionIndex(sessionID)].Goal = nil
		return true, false
	}
	return false, false
}

func (e *Engine) BackgroundStarted()  { e.hookBackground.Add(1) }
func (e *Engine) BackgroundFinished() { e.hookBackground.Done() }
