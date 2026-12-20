package engine

import (
	"context"
	sessions "gcode/internal/session"
	"gcode/internal/session/hooks"
	"slices"
	"strings"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
)

func (e *Engine) runHookRunner(session contracts.Session, run *sessions.Execution, rules []contracts.HookRule, options hooks.Options) (*agent.HookRunner, func(context.Context, agent.HookInput) (agent.HookResult, error)) {
	if len(rules) == 0 {
		return nil, func(context.Context, agent.HookInput) (agent.HookResult, error) { return agent.HookResult{}, nil }
	}
	options.Tools = slices.Clone(options.Tools)
	options.Warnings = slices.Clone(options.Warnings)
	// Background handlers may outlive the session's model and MCP connections.
	redact, _ := e.hookTextRedactorState(session.ID, rules)
	queue := func(execution agent.HookExecution, wakeIdle bool) error {
		execution.Result = hooks.RedactResult(execution.Result, redact)
		execution.Stderr = redact(execution.Stderr)
		return e.queueHookResult(session.ID, execution, wakeIdle)
	}
	runner := agent.NewHookRunner(rules, func(execution agent.HookExecution) error {
		record := hooks.Record(execution, redact)
		title := redact(execution.Result.SessionTitle)
		if execution.Input.Event == contracts.HookSessionStart && !slices.Contains([]string{"startup", "resume", "fork"}, execution.Input.Source) {
			title = ""
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		defer e.evictIdleSessionsLocked()
		if e.state.SessionIndex(session.ID) < 0 {
			// The session may have been deleted while the asynchronous hook was
			// still running. Its late result has no owner and must be dropped.
			return nil
		}
		// An asynchronous hook may finish after the run has settled and the
		// conversation body has been evicted. Load the committed body before
		// appending the completion record so a later queue update cannot replace
		// it with the older disk snapshot.
		if err := e.journal.EnsureLoaded(session.ID); err != nil {
			return err
		}
		goalCleared, queueChanged := false, false
		if !execution.Rule.Async && !execution.Rule.AsyncRewake && execution.Input.Event == contracts.HookUserPromptSubmit &&
			(execution.Result.Deny || execution.Result.Continue != nil && !*execution.Result.Continue) {
			goalCleared, queueChanged = e.rejectHookInputLocked(session.ID, execution.Input.UserInputID, run)
		}
		if title != "" {
			if index := e.state.SessionIndex(session.ID); index >= 0 {
				e.state.Sessions[index].Title = title
			}
		}
		message := contracts.Message{
			ID: contracts.NewID("message"), SessionID: session.ID, TurnID: run.ID,
			Role: "assistant", CreatedAt: time.Now(),
			Blocks: []contracts.Block{{ID: contracts.NewID("block"), Kind: "hook", Hook: &record}},
		}
		e.state.Messages[session.ID] = append(e.state.Messages[session.ID], message)
		if err := e.persistLocked(session.ID); err != nil {
			return err
		}
		if title != "" {
			e.publishLocked(contracts.Event{Kind: contracts.EventSessionUpdated, SessionID: session.ID})
		}
		if queueChanged {
			e.publishLocked(contracts.Event{Kind: contracts.EventQueueChanged, SessionID: session.ID, RunID: run.ID})
		}
		if goalCleared {
			e.publishLocked(contracts.Event{Kind: contracts.EventGoalChanged, SessionID: session.ID, RunID: run.ID})
		}
		failure := ""
		if execution.Err != nil {
			failure = redact(execution.Err.Error())
		}
		e.publishLocked(contracts.Event{
			Kind: contracts.EventHookFinished, SessionID: session.ID, RunID: run.ID, Message: &message,
			ResourceID: execution.Rule.ID,
			Text:       redact(execution.Output), Error: failure, ExitCode: record.ExitCode,
		})
		return nil
	}, agent.WithHookEvaluator(hooks.Evaluator(options, session)), agent.WithHookOnceState(options.OnceState),
		agent.WithHookBackgroundContext(e.background), agent.WithHookBackgroundTracker(e),
		agent.WithHookAsyncResult(func(_ context.Context, execution agent.HookExecution) error {
			return queue(execution, false)
		}),
		agent.WithHookRewake(func(_ context.Context, execution agent.HookExecution) error {
			return queue(execution, true)
		}))
	invoke := func(ctx context.Context, input agent.HookInput) (agent.HookResult, error) {
		input.SessionID, input.RunID, input.CWD = session.ID, run.ID, session.CWD
		input.EnvFile = options.EnvFile
		input.Environment = options.Environment
		if input.SubagentType == "" {
			input.SubagentType = session.SubagentType
		}
		input.PermissionMode = "bypassPermissions"
		if input.Event == contracts.HookSessionStart {
			_, input.Model, _ = strings.Cut(run.Selection.ModelID, "/")
		}
		if run.Selection.Reasoning != "" {
			input.Effort = &agent.HookEffort{Level: run.Selection.Reasoning}
		}
		if run.Subagent != nil {
			input.ParentSessionID = run.Subagent.ParentSessionID
			input.AgentID = session.ID
			if input.Event == contracts.HookStop {
				input.Event = contracts.HookSubagentStop
			}
		}
		if !runner.MatchesInput(input) {
			return agent.HookResult{}, nil
		}
		transcriptSession := session.ID
		if run.Subagent != nil && (input.Event == contracts.HookSubagentStart || input.Event == contracts.HookSubagentStop) {
			transcriptSession = run.Subagent.ParentSessionID
			input.SessionID = transcriptSession
		}
		path, err := e.writeHookTranscript(transcriptSession, rules)
		if err != nil {
			return agent.HookResult{}, err
		}
		input.TranscriptPath = path
		if input.Event == contracts.HookSubagentStop {
			childPath, err := e.writeHookTranscript(session.ID, rules)
			if err != nil {
				return agent.HookResult{}, err
			}
			input.AgentTranscriptPath = childPath
		}
		result, err := runner.Run(ctx, input)
		return hooks.RedactResult(result, redact), err
	}
	return runner, invoke
}

func (e *Engine) rejectHookInputLocked(sessionID, inputID string, run *sessions.Execution) (goalCleared, queueChanged bool) {
	if inputID == "" {
		return false, false
	}
	if i := e.queuedIndexLocked(inputID, sessionID); i >= 0 {
		e.state.Queue = slices.Delete(e.state.Queue, i, i+1)
		return false, true
	}
	e.journal.Transcripts[sessionID].Reject(inputID)
	run.SideChat.Reject(inputID)
	if goal := e.goalLocked(run.Goal); goal != nil && goal.InitialInputID == inputID {
		e.state.Sessions[e.state.SessionIndex(sessionID)].Goal = nil
		return true, false
	}
	return false, false
}

func (e *Engine) BackgroundStarted()  { e.hookBackground.Add(1) }
func (e *Engine) BackgroundFinished() { e.hookBackground.Done() }
