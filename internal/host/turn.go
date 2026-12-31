package host

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"gcode/internal/mcp"
	"gcode/internal/memory"
	"gcode/internal/model"
	"gcode/internal/resources"
	sessions "gcode/internal/session"
	"gcode/internal/session/hooks"
	"gcode/internal/session/progress"
	"gcode/internal/session/queue"
)

type turn struct {
	live          sessionModel
	session       contracts.Session
	requestID     string
	profiles      []contracts.SubagentProfile
	hooks         []contracts.HookRule
	once          *agent.HookOnceState
	skipStart     bool
	source        string
	assignedAgent string
	readOnly      bool
	boardTask     bool
	browser       browserRoute
	pendingHTML   string
	toolIDs       map[string]string
}

func (t *turn) tools(ctx context.Context, loaded resources.Runtime, skills *turnSkills) (sessions.Prompt, []agent.Tool, error) {
	e, run, session := t.live.core, t.live.run, t.session
	child := run.Subagent
	root := e.storage.ConfigDirectory()
	target := t.live.target
	prompt := sessions.Prompt{Shell: e.shellRuntime().Name, Directory: session.CWD, Language: run.General.Language}
	if child != nil {
		prompt.Child = &child.Profile
	} else if t.assignedAgent != "" {
		for _, profile := range contracts.EnabledSubagentProfiles(loaded.Profiles) {
			if profile.ID == t.assignedAgent {
				prompt.Child = &profile
				prompt.ReadOnlyRole = t.readOnly
				break
			}
		}
		if prompt.Child == nil {
			return prompt, nil, fmt.Errorf("assigned agent %q is unavailable", t.assignedAgent)
		}
	}
	e.mu.Lock()
	saved := e.journal.Transcripts[session.ID].Prompt
	if saved.Directory == session.CWD {
		prompt.Frozen = saved
	}
	e.mu.Unlock()
	if !session.CreatedAt.IsZero() {
		prompt.StartDate = session.CreatedAt.Local().Format(time.DateOnly)
	}
	tools, toolErr := e.sessionRuntimeTools(session, loaded)
	if t.browser.check() == nil {
		prompt.Browser = t.browser.engine
		tools = append(tools, e.browserTools(t.browser, slices.Contains(target.model.InputTypes, "image"), prompt.ReadOnly())...)
	}
	remote, mcpWarnings, mcpErr := e.loadMCPTools(ctx, root, session, loaded.Environment)
	remote, skipped := sessions.FilterMCPTools(remote, target.provider.Protocol)
	reportResourceWarnings(len(loaded.Warnings), len(mcpWarnings), len(skipped))
	tools = append(tools, remote...)
	toolErr = errors.Join(toolErr, mcpErr)
	tools = append(tools, progress.Tool{})
	if prompt.Child == nil && !t.boardTask {
		tools = append(tools, e.goalTools(session.ID, run)...)
		prompt.Delegates = contracts.EnabledSubagentProfiles(loaded.Profiles)
		slices.SortFunc(prompt.Delegates, func(a, b contracts.SubagentProfile) int { return strings.Compare(a.ID, b.ID) })
		if len(prompt.Delegates) > 0 {
			tools = append(tools, e.delegationTool(session.ID, run, prompt.Delegates), e.subagentMessageTool(session.ID, run, prompt.Delegates))
		}
	} else if child != nil {
		tools = append(tools, e.subagentMessageTool(session.ID, run, nil))
	}
	questionTool := agent.QuestionTool{Ask: func(ctx context.Context, pages []contracts.QuestionPage) ([]contracts.QuestionAnswer, error) {
		return e.askQuestion(ctx, session.ID, run, pages)
	}}
	tools = append(tools, questionTool)
	if prompt.Child == nil {
		tools = append(tools, sessions.LinkedReader{SourceID: session.ID, Read: e.readLinkedSession})
		tools = append(tools, t.htmlTools(slices.Contains(target.model.InputTypes, "image"))...)
	}
	skills.fork = len(prompt.Delegates) > 0
	tools = append(tools, t.skillTool(skills, prompt.Delegates))
	return prompt, prompt.SelectTools(tools), toolErr
}

func (t *turn) execute(ctx context.Context, history []model.Message) error {
	e, run, session := t.live.core, t.live.run, t.session
	isRepo, err := e.refreshRunSource(ctx, session, run, gitworkspace.InspectSource)
	if err != nil {
		if errors.Is(err, gitworkspace.ErrWorktreeChanged) {
			return err
		}
		log.Printf("save conversation source context: %v", err)
	}
	loaded, resourcesErr := e.prepareRuntimeResources(ctx, e.storage.ConfigDirectory(), session, t.profiles)
	if resourcesErr != nil {
		return resourcesErr
	}
	skills := newTurnSkills(&loaded.Catalog, session.CWD, t.live.target.model.ContextWindow)
	prompt, tools, toolErr := t.tools(ctx, loaded, skills)
	if toolErr != nil {
		return toolErr
	}
	prompt.GitRepository = isRepo
	var search *mcp.SearchTool
	for _, tool := range tools {
		if v, ok := tool.(mcp.SearchTool); ok {
			search = &v
			break
		}
	}
	preparePrompt := func(req *model.Request, goal string) {
		if prompt.Child == nil || !prompt.Child.SkipProjectInstructions {
			prompt.Instructions = resources.Instructions(e.storage.ConfigDirectory(), session.CWD)
		}
		delta := prepareListings(req, &prompt, skills, search, goal, time.Now().Format(time.DateOnly))
		t.attachListings(req, delta)
	}
	auxiliary := t.live
	auxiliary.trackReply = false
	_, invokeHook := e.runHookRunner(session, run, append(t.hooks, loaded.Hooks...), hooks.Options{
		Protocol: t.live.target.provider.Protocol, Model: auxiliary, Tools: tools, EnvFile: loaded.EnvFile, Environment: loaded.Environment, OnceState: t.once,
	})
	e.mu.Lock()
	run.Hook = invokeHook
	e.mu.Unlock()
	if child := run.Subagent; child != nil {
		started, err := child.Start(ctx, session.ID)
		if err != nil {
			return err
		}
		if started.Continue != nil && !*started.Continue {
			return nil
		}
		if started.Context != "" {
			input := agent.ReminderMessage(started.Context)
			history = append([]model.Message{input}, history...)
			e.mu.Lock()
			e.journal.Transcripts[session.ID].Prepend(input)
			err = e.saveRunLocked(session.ID, run)
			e.mu.Unlock()
			if err != nil {
				return err
			}
		}
	}
	history, err = e.journal.ExecutionImages(session.StorageRootID, history)
	if err != nil {
		return err
	}
	remember := t.turnMemory()
	if remember != nil {
		tools = append(tools, remember.boundTool())
	}
	return agent.Run(ctx, agent.Options{
		Model: t.live, Request: model.Request{History: history, Effort: session.ReasoningLevel},
		CWD: session.CWD, Tools: tools, ToolAllowed: func(name string) bool {
			if contracts.ToolKindFor(name) == contracts.ToolBrowser {
				return t.browser.check() == nil
			}
			if name == memory.ToolName {
				return remember != nil && remember.tool != nil && e.memories.Enabled()
			}
			return e.mcpSessions.Active(session.ID, name)
		},
		Hook: invokeHook, HookSource: t.source, SkipSessionStart: t.skipStart,
		CommitPreparedInput: remember.afterAdmission(t.commitInput), Record: remember.afterAdmission(t.record),
		Pending: t.pending, Idle: t.idle, StoreToolOutput: t.storeOutput,
		Emit: t.emit,
		PrepareRequest: func(ctx context.Context, req model.Request, overflow error) (model.Request, error) {
			goal := ""
			if run.Subagent == nil {
				e.mu.Lock()
				if g := e.goalLocked(run.Goal); g != nil {
					goal = run.Continuation.Admit(g)
				}
				e.mu.Unlock()
			}
			if remember != nil {
				prompt.Memory = e.memories.Prompt(session, remember.input)
			}
			preparePrompt(&req, goal)
			prepared, err := t.live.prepareRequest(ctx, req, overflow)
			if err == nil && prepared.ContextChange == "compacted" {
				preparePrompt(&prepared, goal)
			}
			return prepared, err
		},
	})
}

func (t *turn) emit(event agent.Event) error {
	// Providers may reuse call IDs across rounds. Only the host's view of
	// the event needs a turn-wide ID. Starts precede all concurrent updates.
	switch tool := event.(type) {
	case agent.ToolStarted:
		if t.toolIDs == nil {
			t.toolIDs = make(map[string]string)
		}
		id := tool.Call.ID
		if _, exists := t.toolIDs[id]; exists {
			tool.Call.ID = contracts.NewID("tool")
		}
		t.toolIDs[id] = tool.Call.ID
		event = tool
	case agent.ToolInputChanged:
		tool.Call.ID = t.toolIDs[tool.Call.ID]
		event = tool
	case agent.ToolEnded:
		tool.Call.ID = t.toolIDs[tool.Call.ID]
		event = tool
	}
	err := t.live.core.applyAgentEvent(t.session.ID, t.live.run.ID, event)
	if ended, ok := event.(agent.ToolEnded); ok && ended.Call.Name == "html_render" {
		return t.finishHTML(ended, err)
	}
	return err
}

func (t *turn) commitInput(input model.Message) error {
	e, id := t.live.core, t.session.ID
	e.mu.Lock()
	defer e.mu.Unlock()
	transcript := e.journal.Transcripts[id]
	before := *transcript
	transcript.ReplaceInput(input)
	if err := e.saveRunLocked(id, t.live.run); err != nil {
		if !errors.Is(err, context.Canceled) {
			*e.journal.Transcripts[id] = before
		}
		return err
	}
	t.live.run.SideChat.ReplaceInput(input)
	return nil
}

func (t *turn) storeOutput(ctx context.Context, text string) (string, error) {
	e := t.live.core
	path, err := e.journal.StoreOutput(ctx, t.session, text)
	if !retryableStorageError(err) {
		return path, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	err = e.waitForStorageLocked(t.session.ID, t.live.run.Stopping(), err, func() error {
		return e.withStateUnlocked(true, func() error {
			var writeErr error
			path, writeErr = e.journal.StoreOutput(ctx, t.session, text)
			return writeErr
		})
	})
	return path, err
}

func (t *turn) record(message model.Message) error {
	e, run, id := t.live.core, t.live.run, t.session.ID
	e.mu.Lock()
	defer e.mu.Unlock()
	run.Continuation.Record(message)
	if message.Role == "user" && len(message.InputIDs) == 1 {
		return e.retryRunSaveLocked(id, run, func() error {
			transcript := e.journal.Transcripts[id]
			before := *transcript
			transcript.Append(message)
			if err := e.commitSteeringLocked(id, run, message); err != nil {
				*transcript = before
				return err
			}
			return nil
		})
	}
	transcript := e.journal.Transcripts[id]
	before := *transcript
	transcript.Append(message)
	if message.Role == "tool" || len(message.Calls) > 0 {
		if err := e.saveRunLocked(id, run); err != nil {
			if errors.Is(err, context.Canceled) {
				return err
			}
			*e.journal.Transcripts[id] = before
			return fmt.Errorf("cannot persist tool execution: %w", err)
		}
		return nil
	}
	if message.UserInput {
		run.SideChat = transcript.SideChatBoundary()
	}
	e.journal.MarkDirty(id)
	if time.Since(run.LastPersist) < messagePersistInterval {
		return nil
	}
	run.LastPersist = time.Now()
	return e.retryRunSaveLocked(id, run, func() error { return e.persistProgressLocked(id) })
}

func (t *turn) pending() ([]model.Message, error) {
	e := t.live.core
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.pendingInputsLocked(t.session.ID)
}

func (t *turn) idle(ctx context.Context, _ model.Request) ([]model.Message, error) {
	e, run := t.live.core, t.live.run
	e.mu.Lock()
	defer e.mu.Unlock()
	// A user or coordinator may have sent input while the stop hook ran.
	// Drain it or close admission under the same transaction as the sender.
	pending, err := e.pendingInputsLocked(t.session.ID)
	if err != nil || len(pending) != 0 {
		return pending, err
	}
	if child := run.Subagent; child != nil {
		child.Closing = true
	} else {
		pending = e.continueGoalLocked(run)
	}
	run.InputClosed = len(pending) == 0
	return pending, ctx.Err()
}

func (t *turn) finish(runCtx context.Context, runErr error) {
	e, run, session := t.live.core, t.live.run, t.session
	child, requestID := run.Subagent, t.requestID
	if runErr != nil {
		run.Stop()
	}
	e.mu.Lock()
	run.InputClosed = true
	e.finishBrowserLocked(t.browser)
	if child != nil {
		child.Closing = true
		e.state.Queue = queue.DiscardCoordinatorMessages(e.state.Queue, session.ID)
	}
	run.Output = sessions.FinalReply(e.journal.Transcripts[session.ID].History)
	captured := run.ReplyChanges
	run.ReplyChanges = nil
	e.mu.Unlock()
	fileChanges := captured.Summary()
	if child != nil && runErr == nil {
		// Preserve accepted child results before publishing completion.
		// File I/O stays outside the core lock, including after cancellation.
		output, err := agent.PrepareOutput(
			context.WithoutCancel(runCtx),
			t.storeOutput,
			model.Message{Text: run.Output},
		)
		if err != nil {
			runErr = fmt.Errorf("cannot preserve subagent result: %w", err)
		} else {
			run.Output, run.OutputFile = output.Text, output.OutputFile
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.evictIdleSessionsLocked()
	if runErr == nil {
		runErr = runCtx.Err()
	}
	if child == nil {
		e.finishGoalTurnLocked(run, runErr)
	}
	result := sessions.Outcome{SessionID: session.ID, RunID: run.ID, ReplyID: run.Reply.ID, OutputFile: run.OutputFile,
		Changes: fileChanges, At: time.Now(), Err: runErr}
	result.Finish(&e.state)
	if run.AutomationID != "" {
		defer e.scheduler.Wake()
	}
	delete(e.runs, session.ID)
	if child != nil {
		e.finishSubagentLocked(session, run, runErr)
	}
	e.refreshProjectFilesLocked(session.ProjectID)
	queueChanged := queue.Settle(&e.state, session.ID, runErr != nil)
	persistErr := e.saveFinishedRunLocked(session.ID, run)
	if retryableStorageError(persistErr) {
		if errors.Is(persistErr, context.Canceled) {
			runErr = context.Canceled
			if child != nil {
				e.finishSubagentLocked(session, run, runErr)
			}
		}
	} else if persistErr != nil {
		if child == nil {
			e.finishGoalTurnLocked(run, persistErr)
		}
		runErr = errors.Join(runErr, fmt.Errorf("cannot save execution history: %w", persistErr))
		for i := range e.state.Runs {
			if e.state.Runs[i].ID == run.ID {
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
	if persistErr != nil {
		queueChanged = queue.Settle(&e.state, session.ID, true) || queueChanged
	}
	if queueChanged {
		e.publishLocked(contracts.Event{Kind: contracts.EventQueueChanged, SessionID: session.ID, RunID: run.ID})
	}
	if child != nil {
		e.publishLocked(contracts.Event{Kind: contracts.EventSubagentFinished, SessionID: child.ParentSessionID})
		if persistErr == nil && child.Background {
			e.resumeAfterTaskLocked(child.ParentSessionID, run.Goal)
		}
	}
	e.journal.Logf(session, "run.finished run=%q request=%q failed=%t canceled=%t persistence_failed=%t", run.ID, requestID, runErr != nil && !errors.Is(runErr, context.Canceled), errors.Is(runErr, context.Canceled), persistErr != nil)
	e.publishLocked(contracts.Event{Kind: contracts.EventRunFinished, SessionID: session.ID, RunID: run.ID, RequestID: requestID})
	run.Finish(runErr)
	if runErr == nil && persistErr == nil && !e.closed && child == nil {
		if next, err := e.handoffNextQueuedLocked(session.ID); err != nil {
			if queue.Settle(&e.state, session.ID, true) {
				err = errors.Join(err, e.persistLocked(session.ID))
			}
			e.journal.Logf(session, "queue handoff failed: %v", err)
			e.publishLocked(contracts.Event{Kind: contracts.EventQueueChanged, SessionID: session.ID, Text: err.Error()})
			runErr = err
		} else if next {
			return
		}
	}
	e.noteProjectWorkLocked(session.ID, run.Output, runErr)
}
