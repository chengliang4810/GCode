package engine

import (
	"context"
	"errors"
	"fmt"
	"gcode/internal/gitworkspace"
	"log"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	sessions "gcode/internal/session"
	"gcode/internal/session/progress"
	"gcode/internal/session/queue"
)

type turn struct {
	live        sessionModel
	session     contracts.Session
	requestID   string
	environment map[string]string
	profiles    []contracts.SubagentProfile
	hooks       []contracts.HookRule
	once        *agent.HookOnceState
	skipStart   bool
	source      string
}

func (t *turn) tools(ctx context.Context, resources runtimeResources) (sessions.Prompt, []agent.Tool, error) {
	e, run, session := t.live.core, t.live.run, t.session
	child := run.subagent
	root := e.storage.ConfigDirectory()
	searchSettings := run.general.WebSearch
	target := t.live.target
	prompt := sessions.Prompt{Directory: session.CWD, Shell: run.general.Shell, PlanMode: session.PlanMode, SideChat: session.SideChat, Skills: resources.instructions()}
	if child != nil {
		prompt.Child = &child.profile
	}
	if child == nil || !child.profile.SkipProjectInstructions {
		prompt.Instructions = loadInstructions(root, session.CWD)
	}
	tools, toolErr := e.sessionRuntimeTools(session, resources.envFile)
	remote, mcpWarnings, mcpErr := e.loadMCPTools(ctx, root, session, t.environment)
	remote, skipped := filterMCPToolsForProtocol(remote, target.provider.Protocol)
	mcpWarnings = append(append(resources.warnings, mcpWarnings...), skipped...)
	tools = append(tools, remote...)
	toolErr = errors.Join(toolErr, mcpErr)
	prompt.Warnings = mcpWarnings
	prompt.MCP = e.mcpSessions.Instructions(session.ID)
	if searchSettings.Enabled {
		tools = append(tools, agent.NewWebSearchTool(&agent.WebSearchConfig{Endpoint: searchSettings.Endpoint, Token: searchSettings.Token}))
	}
	if !session.PlanMode {
		tools = append(tools, progress.Tool{})
	}
	if child == nil {
		if !session.PlanMode {
			tools = append(tools, e.goalTools(session.ID, run)...)
		}
		prompt.Delegates = contracts.EnabledSubagentProfiles(resources.profiles)
		if len(prompt.Delegates) > 0 {
			tools = append(tools, e.delegationTool(session.ID, run, prompt.Delegates))
		}
	}
	questionTool := agent.QuestionTool{Ask: func(ctx context.Context, pages []contracts.QuestionPage) ([]contracts.QuestionAnswer, error) {
		return e.askQuestion(ctx, session.ID, run, pages)
	}}
	tools = append(tools, questionTool)
	if child == nil {
		tools = append(tools, e.readSessionTool(session.ID))
	}
	return prompt, prompt.SelectTools(tools), toolErr
}

func (t *turn) execute(ctx context.Context, history []model.Message) error {
	e, run, session := t.live.core, t.live.run, t.session
	if err := e.refreshRunSource(ctx, session, run, gitworkspace.InspectSource); err != nil {
		log.Printf("save conversation source context: %v", err)
	}
	resources, resourcesErr := e.prepareRuntimeResources(e.storage.ConfigDirectory(), session, t.profiles)
	prompt, tools, toolErr := t.tools(ctx, resources)
	auxiliary := t.live
	auxiliary.trackReply = false
	_, invokeHook := e.runHookRunner(session, run, append(t.hooks, resources.hooks...), hookRuntimeOptions{
		Protocol: t.live.target.provider.Protocol, Model: auxiliary, Tools: tools, Warnings: prompt.Warnings, EnvFile: resources.envFile, OnceState: t.once,
	})
	e.mu.Lock()
	run.hook = invokeHook
	e.mu.Unlock()
	if err := errors.Join(resourcesErr, toolErr); err != nil {
		return err
	}
	if child := run.subagent; child != nil {
		started, err := e.subagentStartHook(ctx, session, child)
		if err != nil {
			return err
		}
		if started.Continue != nil && !*started.Continue {
			return nil
		}
		if started.Context != "" {
			input := model.Message{Role: "user", Text: "<system-reminder>\n" + started.Context + "\n</system-reminder>"}
			history = append([]model.Message{input}, history...)
			e.mu.Lock()
			e.journal.Transcripts[session.ID].Prepend(input)
			err = e.persistLocked(session.ID)
			e.mu.Unlock()
			if err != nil {
				return err
			}
		}
	}
	history, err := e.journal.ExecutionImages(session.StorageRootID, history)
	if err != nil {
		return err
	}
	return agent.Run(ctx, agent.Options{
		Model: t.live, Request: model.Request{History: history, Effort: session.ReasoningLevel},
		CWD: session.CWD, Tools: tools, ToolAllowed: func(name string) bool { return e.mcpSessions.Active(session.ID, name) },
		Hook: invokeHook, HookSource: t.source, SkipSessionStart: t.skipStart,
		CommitPreparedInput: t.commitInput, Record: t.record, Pending: t.pending, Idle: t.idle, StoreToolOutput: t.storeOutput,
		Emit: func(event agent.Event) error { return e.applyAgentEvent(session.ID, run.id, event) },
		PrepareRequest: func(ctx context.Context, req model.Request, overflow error) (model.Request, error) {
			req.System = prompt.System(req.Tools)
			return t.live.prepareRequest(ctx, req, overflow)
		},
	})
}

func (t *turn) commitInput(input model.Message) error {
	e, id := t.live.core, t.session.ID
	e.mu.Lock()
	defer e.mu.Unlock()
	transcript := e.journal.Transcripts[id]
	before := *transcript
	transcript.ReplaceInput(input)
	if err := e.persistLocked(id); err != nil {
		*transcript = before
		return err
	}
	return nil
}

func (t *turn) storeOutput(ctx context.Context, text string) (string, error) {
	return t.live.core.journal.StoreOutput(ctx, t.session, text)
}

func (t *turn) record(message model.Message) error {
	e, run, id := t.live.core, t.live.run, t.session.ID
	e.mu.Lock()
	defer e.mu.Unlock()
	transcript := e.journal.Transcripts[id]
	before := *transcript
	transcript.Append(message)
	switch {
	case message.Role == "user" && len(message.InputIDs) == 1:
		if err := e.commitSteeringLocked(id, run, message); err != nil {
			*transcript = before
			return err
		}
		return nil
	case message.Role == "tool" || len(message.Calls) > 0:
		if err := e.persistLocked(id); err != nil {
			*transcript = before
			return fmt.Errorf("cannot persist tool execution: %w", err)
		}
		return nil
	case message.UserInput:
		run.sideChat = transcript.SideChatBoundary()
	}
	e.journal.MarkDirty(id)
	if time.Since(run.lastPersist) < messagePersistInterval {
		return nil
	}
	run.lastPersist = time.Now()
	return e.persistProgressLocked(id)
}

func (t *turn) pending() ([]model.Message, error) {
	e := t.live.core
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.pendingInputsLocked(t.session.ID)
}

func (t *turn) idle(ctx context.Context, _ model.Request) ([]model.Message, error) {
	e, run := t.live.core, t.live.run
	if run.subagent != nil {
		return nil, nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.continueGoalLocked(run), ctx.Err()
}

func (t *turn) finish(runCtx context.Context, runErr error) {
	e, run, session := t.live.core, t.live.run, t.session
	child, requestID := run.subagent, t.requestID
	if runErr != nil {
		run.Stop()
	}
	e.mu.Lock()
	run.output = sessions.FinalReply(e.journal.Transcripts[session.ID].History)
	captured := run.replyChanges
	run.replyChanges = nil
	e.mu.Unlock()
	fileChanges := summarizeReplyFiles(captured)
	if child != nil && runErr == nil {
		// Preserve accepted child results before publishing completion.
		// File I/O stays outside the core lock, including after cancellation.
		output, err := agent.PrepareOutput(
			context.WithoutCancel(runCtx),
			t.storeOutput,
			model.Message{Text: run.output},
		)
		if err != nil {
			runErr = fmt.Errorf("cannot preserve subagent result: %w", err)
		} else {
			run.output, run.outputFile = output.Text, output.OutputFile
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.evictIdleSessionsLocked()
	if runErr == nil {
		runErr = runCtx.Err()
	}
	if runErr == nil && session.PlanMode && child == nil {
		runErr = e.capturePlanLocked(session, run.id)
	}
	if child == nil {
		e.finishGoalTurnLocked(run, runErr)
	}
	result := sessions.Outcome{SessionID: session.ID, RunID: run.id, ReplyID: run.reply.ID, OutputFile: run.outputFile,
		Changes: fileChanges, At: time.Now(), Err: runErr}
	var attempt *contracts.AutomationRun
	if record := result.Finish(&e.state); record != nil {
		attempt = e.settleRunAutomationLocked(record)
	}
	delete(e.runs, session.ID)
	if child != nil {
		e.finishSubagentLocked(session, run, runErr)
	}
	e.refreshProjectFilesLocked(session.ProjectID)
	queueChanged := runErr != nil && queue.RestoreFollowUps(e.state.Queue, session.ID)
	persistErr := e.persistLocked(session.ID)
	if persistErr != nil {
		if child == nil {
			e.finishGoalTurnLocked(run, persistErr)
		}
		runErr = errors.Join(runErr, fmt.Errorf("cannot save execution history: %w", persistErr))
		for i := range e.state.Runs {
			if e.state.Runs[i].ID == run.id {
				e.state.Runs[i].Status = contracts.RunStatusFailed
				e.state.Runs[i].FinishReason = contracts.FinishReasonError
				e.state.Runs[i].Error = runErr.Error()
			}
		}
		if index := e.state.SessionIndex(session.ID); index >= 0 {
			e.state.Sessions[index].Status = contracts.Errored
			e.state.Sessions[index].LastOutcome = "failed"
		}
		if child != nil {
			e.finishSubagentLocked(session, run, runErr)
		}
		e.refreshStatisticsLocked()
	}
	if queueChanged || persistErr != nil && queue.RestoreFollowUps(e.state.Queue, session.ID) {
		e.publishLocked(contracts.Event{Kind: contracts.EventQueueChanged, SessionID: session.ID, RunID: run.id})
	}
	e.publishAutomationSettlementLocked(attempt, persistErr)
	if child != nil {
		e.publishLocked(contracts.Event{Kind: contracts.EventSubagentFinished, SessionID: child.parentSessionID})
		if persistErr == nil && child.background {
			e.resumeAfterTaskLocked(child.parentSessionID, run.goal)
		}
	}
	e.journal.Logf(session, "run.finished run=%q request=%q failed=%t canceled=%t persistence_failed=%t", run.id, requestID, runErr != nil && !errors.Is(runErr, context.Canceled), errors.Is(runErr, context.Canceled), persistErr != nil)
	e.publishLocked(contracts.Event{Kind: contracts.EventRunFinished, SessionID: session.ID, RunID: run.id, RequestID: requestID})
	run.Finish(runErr)
	if runErr == nil && persistErr == nil && !e.closed && child == nil {
		if _, err := e.handoffNextQueuedLocked(session.ID); err != nil {
			if queue.RestoreFollowUps(e.state.Queue, session.ID) {
				err = errors.Join(err, e.persistLocked(session.ID))
			}
			e.journal.Logf(session, "queue handoff failed: %v", err)
			e.publishLocked(contracts.Event{Kind: contracts.EventQueueChanged, SessionID: session.ID, Text: err.Error()})
		}
	}
}
