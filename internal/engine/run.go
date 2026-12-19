package engine

import (
	"context"
	"errors"
	"fmt"
	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/progress"
	"gcode/internal/session/queue"
	"gcode/internal/streamtext"
	"log"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
)

// messagePersistInterval bounds how often a running turn rewrites its
// conversation. A host ticker flushes skipped records even while a tool is
// waiting. This is a scheduling interval, not a hard bound on disk latency.
const messagePersistInterval = 5 * time.Second

func (e *Engine) sendLocked(send contracts.SendRequest) error {
	return e.sendWithCheckoutLocked(send, nil)
}

func (e *Engine) sendWithCheckoutLocked(send contracts.SendRequest, checkout *checkoutResult) error {
	replacing := send.ReplaceMessageID != ""
	for _, refs := range e.state.RepoRefs {
		if refs.Scope.ProjectID == send.ProjectID && refs.Switching != "" {
			return errors.New("wait for the project's branch switch to finish")
		}
	}
	if !replacing && strings.TrimSpace(contracts.PlainPrompt(send.Text)) == "/compact" {
		return e.compactLocked(send.SessionID, send.RequestID)
	}
	if send.Delivery != "" && send.Delivery != "follow-up" && send.Delivery != "steer" {
		return errors.New("invalid message delivery")
	}
	if send.RequestID != "" {
		for _, run := range e.state.Runs {
			if run.RequestID == send.RequestID {
				return nil
			}
		}
		for _, queued := range e.state.Queue {
			if queued.RequestID == send.RequestID {
				return nil
			}
		}
	}
	if !replacing {
		if handled, err := e.planCommandLocked(&send); handled || err != nil {
			return err
		}
		if handled, err := e.goalTextLocked(send, checkout); handled {
			if err == nil && checkout != nil {
				checkout.accepted = true
			}
			return err
		}
	}
	if replacing {
		if err := e.replaceUserMessageLocked(&send); err != nil {
			return err
		}
	}
	if strings.TrimSpace(send.Text) == "" && len(send.Attachments) == 0 {
		return errors.New("message is empty")
	}
	sessionID := send.SessionID
	index := e.sessionIndex(sessionID)
	created := index < 0
	var session contracts.Session
	if sessionID != "" && index < 0 {
		return errors.New("session not found")
	}
	if index >= 0 {
		if err := e.ensureSessionDataLocked(sessionID); err != nil {
			return err
		}
		for _, message := range e.state.Messages[sessionID] {
			if send.RequestID != "" && message.RequestID == send.RequestID {
				return nil
			}
		}
		session = e.state.Sessions[index]
		if session.ManagedExecution() {
			return errors.New("managed execution sessions are read-only")
		}
	} else {
		rootID := ""
		if checkout != nil {
			rootID = checkout.storageRootID
		}
		for _, attachment := range send.Attachments {
			if attachment.StorageRootID != "" {
				if rootID != "" && rootID != attachment.StorageRootID {
					return errors.New("draft attachments belong to different storage roots")
				}
				rootID = attachment.StorageRootID
			}
		}
		var err error
		session, err = e.newSessionLocked(send.ProjectID, "", rootID)
		if err != nil {
			return err
		}
		sessionID = session.ID
		session.PlanMode = send.PlanMode
		index = 0
	}
	if checkout != nil && created {
		session.CWD, session.Branch, session.WorktreeID = checkout.cwd, checkout.branch, checkout.worktreeID
		session.SourceContext = checkout.source
		e.applyGitProjectLocked(session.ProjectID, checkout.repo)
	}
	var selectedModel, selectedReasoning *string
	if send.ModelID != "" {
		selectedModel = &send.ModelID
	}
	if send.ReasoningLevel != "" {
		selectedReasoning = &send.ReasoningLevel
	}
	if selectedModel != nil || selectedReasoning != nil {
		if err := e.setSessionModelLocked(&session, selectedModel, selectedReasoning); err != nil {
			return err
		}
	}
	promptCWD, err := e.sessionPromptDirectoryLocked(session)
	if err != nil {
		return err
	}
	e.state.Sessions[index] = session
	prompt := ""
	switch {
	case checkout != nil && checkout.input != nil && !session.PlanMode:
		prompt = checkout.prompt
	default:
		var err error
		prompt, err = e.expandPromptLocked(promptCWD, send.Text)
		if err != nil {
			return err
		}
	}
	if run := e.runs[sessionID]; run != nil {
		if run.compacting {
			return errors.New("wait for context compaction to finish before sending")
		}
		if queue.Size(e.state.Queue, sessionID) >= 100 {
			return errors.New("session message queue is full")
		}
		e.state.Queue = append(e.state.Queue, contracts.QueuedMessage{ID: id("queue"), RequestID: send.RequestID, SessionID: sessionID, Text: send.Text, Prompt: prompt, Delivery: send.Delivery, Attachments: slices.Clone(send.Attachments), Annotations: slices.Clone(send.Annotations), DeviceID: send.DeviceID, Branch: send.Branch, WorktreeID: send.WorktreeID, ModelID: session.ModelID, ReasoningLevel: session.ReasoningLevel, CreatedAt: time.Now()})
		if err := e.persistLocked(session.ID); err != nil {
			return err
		}
		e.publishLocked(contracts.Event{Kind: "queue.changed", SessionID: sessionID, RequestID: send.RequestID, RunID: run.id})
		return nil
	}
	var message model.Message
	if checkout != nil && checkout.input != nil && !session.PlanMode {
		message = *checkout.input
	} else {
		var inputErr error
		message, inputErr = e.inputMessageLocked(prompt, send.Attachments)
		if inputErr != nil {
			return inputErr
		}
	}
	message.SourceText = send.Text
	e.appendUserLocked(sessionID, send.Text)
	messages := e.state.Messages[sessionID]
	messages[len(messages)-1].RequestID = send.RequestID
	message.InputIDs = []string{messages[len(messages)-1].ID}
	e.appendTaskInputLocked(session, message)
	user := &messages[len(messages)-1]
	for _, attachment := range send.Attachments {
		user.Blocks = append(user.Blocks, contracts.Block{ID: id("block"), Kind: "attachment", Attachment: &attachment})
	}
	for _, item := range send.Annotations {
		annotation := item.Bounded()
		user.Blocks = append(user.Blocks, contracts.Block{ID: id("block"), Kind: "annotation", Annotation: &annotation})
	}
	initialTitle := session.SetInitialTitle(contracts.DisplayPrompt(send.Text))
	if err := e.startLocked(session, send.RequestID); err != nil {
		return err
	}
	if checkout != nil {
		checkout.accepted = true
	}
	if initialTitle {
		e.startNamingLocked(session, send.Text)
	}
	return nil
}

func (e *Engine) appendTaskInputLocked(session contracts.Session, message model.Message) {
	e.history[session.ID] = append(e.history[session.ID], message)
	e.context[session.ID] = append(e.context[session.ID], message)
}

func (e *Engine) appendUserLocked(sessionID, text string) {
	message := contracts.Message{ID: id("message"), SessionID: sessionID, Role: "user", CreatedAt: time.Now(), Blocks: []contracts.Block{{ID: id("block"), Kind: "text", Text: text}}}
	e.state.Messages[sessionID] = append(e.state.Messages[sessionID], message)
}

func (e *Engine) resolveModel(key string) (model.Provider, model.Model, error) {
	return resolveConfiguredModel(e.providers, key)
}

func resolveConfiguredModel(providers []model.Provider, key string) (model.Provider, model.Model, error) {
	for _, provider := range providers {
		if !provider.Ready() {
			continue
		}
		for _, m := range provider.Models {
			if m.Disabled {
				continue
			}
			if provider.ID+"/"+m.ID == key {
				return provider, m, nil
			}
		}
	}
	return model.Provider{}, model.Model{}, errors.New("configure a provider and select a model in Settings")
}

func (e *Engine) resumeTurnLocked(session contracts.Session, requestID string) error {
	e.history[session.ID] = closeInterruptedCalls(e.history[session.ID])
	e.context[session.ID] = closeInterruptedCalls(e.context[session.ID])
	e.appendTaskInputLocked(session, model.Message{Role: "user", Text: "Continue from the saved state. Inspect any uncertain effects before retrying. Do not repeat completed actions."})
	return e.startLocked(session, requestID)
}

func (e *Engine) startLocked(session contracts.Session, requestID string) error {
	return e.startRunLocked(context.Background(), session, requestID, nil)
}

func (e *Engine) startRunLocked(
	ctx context.Context,
	session contracts.Session,
	requestID string,
	child *subagentExecution,
) error {
	return e.startRunWithModelLocked(ctx, session, requestID, child, nil)
}

func (e *Engine) startRunWithModelLocked(
	ctx context.Context,
	session contracts.Session,
	requestID string,
	child *subagentExecution,
	accepted *taskModel,
) error {

	if err := e.ensureSessionDataLocked(session.ID); err != nil {
		return err
	}
	for _, refs := range e.state.RepoRefs {
		if refs.Scope.ProjectID == session.ProjectID && refs.Switching != "" {
			return errors.New("wait for the project's branch switch to finish")
		}
	}
	config, err := e.projectProfileLocked(session.CWD)
	if err != nil {
		return err
	}
	providers := config.Providers
	if accepted != nil {
		providers = accepted.providers
	}
	if child != nil {
		providers = child.providers
	}
	providers = model.CloneProviders(providers)
	var target modelTarget
	var modelDecision contracts.SubagentModelDecision
	if child != nil {
		modelDecision = newSubagentModelDecision(session)
		selection := contracts.ModelSelection{ModelID: session.ModelID, Reasoning: session.ReasoningLevel}
		var selectionReason string
		target, selectionReason, err = e.selectConcreteSubagentLocked(selection, providers, child.parentSessionID)
		if selectionReason != "" {
			modelDecision.Reason = selectionReason
		}
	} else {
		target, err = concreteTarget(providers, session.ModelID, session.ReasoningLevel)
	}
	if err != nil {
		return err
	}
	session.ModelID, session.ReasoningLevel = target.key(), model.ReasoningLabel(target.effort)
	if _, err := e.bindModelLocked(target.provider, target.model); err != nil {
		return err
	}
	allowWorkspaceMove := child == nil && accepted == nil && !session.ManagedExecution()
	session, err = e.prepareSessionWorkspaceLocked(ctx, session, allowWorkspaceMove)
	if err != nil {
		return err
	}
	if info, err := os.Stat(session.CWD); err != nil {
		return fmt.Errorf("workspace directory: %w", err)
	} else if !info.IsDir() {
		return errors.New("workspace path is not a directory")
	}
	processEnv, err := e.processEnvironment(session.StorageRootID, session.ID)
	if err != nil {
		return err
	}
	runCtx, cancel := context.WithCancel(ctx)
	run := &activeRun{
		general: config.Settings.General,
		cancel:  cancel, id: id("run"), answers: map[string]chan []contracts.QuestionAnswer{},
		done: make(chan struct{}), subagent: child,
		selection: contracts.ModelSelection{ModelID: session.ModelID, Reasoning: session.ReasoningLevel},
		profiles:  contracts.EffectiveSubagentProfiles(e.state.Settings.Subagents),
		model:     target.model, providers: providers,
		modelDecision: modelDecision,
	}
	e.recordSubagentModelLocked(run, target, "")
	if history := e.history[session.ID]; child == nil && accepted == nil && len(history) > 0 {
		last := history[len(history)-1]
		if last.UserInput && last.SourceText != "" {
			run.modelIntents = parseSubagentModelIntents(last.SourceText, providers)
		}
	}
	if child != nil {
		run.goal = child.goal
	} else if session.Goal.Running() {
		run.goal = goalScope{session.ID, session.Goal.ID}
		run.goalRevision = session.Goal.Revision
	}
	e.runs[session.ID] = run
	index := e.sessionIndex(session.ID)
	priorSession := e.state.Sessions[index]
	priorSession.Goal = priorSession.Goal.Clone()
	// Commit the initial title in the same transaction as the accepted turn.
	e.state.Sessions[index].Title = session.Title
	e.state.Sessions[index].TitlePlaceholder = session.TitlePlaceholder
	e.state.Sessions[index].CWD = session.CWD
	e.state.Sessions[index].Branch = session.Branch
	e.state.Sessions[index].WorktreeID = session.WorktreeID
	e.state.Sessions[index].WorktreeMissing = session.WorktreeMissing
	e.state.Sessions[index].SourceContext = session.SourceContext
	if child != nil {
		e.state.Sessions[index].ModelID = session.ModelID
		e.state.Sessions[index].ReasoningLevel = session.ReasoningLevel
	}
	priorHistory, priorContext := e.history[session.ID], e.context[session.ID]
	priorDirty := maps.Clone(e.sessionDirty)
	priorRunCount := len(e.state.Runs)
	e.state.Sessions[index].Status = contracts.Working
	e.state.Sessions[index].UpdatedAt = time.Now()
	if run.goal.id != "" && child == nil {
		goal := e.state.Sessions[index].Goal
		now := time.Now()
		goal.ActiveSince, goal.LastSeenAt, goal.UpdatedAt = &now, now, now
	}
	e.state.Runs = append(e.state.Runs, contracts.Run{ID: run.id, SessionID: session.ID, RequestID: requestID, Status: contracts.RunStatusRunning, StartedAt: time.Now()})
	e.history[session.ID] = closeInterruptedCalls(e.history[session.ID])
	e.context[session.ID] = closeInterruptedCalls(e.context[session.ID])
	run.sideChatHistory = throughLatestHumanInput(e.history[session.ID])
	run.sideChatContext = throughLatestHumanInput(e.context[session.ID])
	history := model.CloneMessages(e.context[session.ID])
	if err := e.persistLocked(session.ID); err != nil {
		delete(e.runs, session.ID)
		e.state.Sessions[index] = priorSession
		e.state.Runs = e.state.Runs[:priorRunCount]
		e.history[session.ID], e.context[session.ID] = priorHistory, priorContext
		e.sessionDirty = priorDirty
		cancel()
		return err
	}
	if child == nil {
		if e.taskModels == nil {
			e.taskModels = make(map[string]taskModel)
		}
		e.taskModels[session.ID] = taskModel{selection: run.selection, providers: run.providers}
	}
	e.sessionLogf(session, "run.started run=%q request=%q", run.id, requestID)
	e.publishLocked(contracts.Event{Kind: "run.started", SessionID: session.ID, RunID: run.id, RequestID: requestID})
	root := e.storage.ConfigDirectory()
	hookRules := contracts.CloneHookRules(e.state.Settings.Hooks)
	profileSnapshot := contracts.CloneSubagentProfiles(e.state.Settings.Subagents)
	searchSettings := run.general.WebSearch
	shell := run.general.Shell
	if e.sessionHookOnce == nil {
		e.sessionHookOnce = map[string]*agent.HookOnceState{}
	}
	if e.sessionStarted == nil {
		e.sessionStarted = map[string]bool{}
	}
	if e.sessionHookOnce[session.ID] == nil {
		e.sessionHookOnce[session.ID] = &agent.HookOnceState{}
	}
	onceState := e.sessionHookOnce[session.ID]
	skipSessionStart := child != nil || e.sessionStarted[session.ID]
	e.sessionStarted[session.ID] = true
	hookSource := "startup"
	for _, previous := range e.state.Runs[:priorRunCount] {
		if previous.SessionID == session.ID {
			hookSource = "resume"
			break
		}
	}
	session.Goal = session.Goal.Clone()
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer cancel()
		defer e.signalSubagentStarted(child)
		if err := e.refreshRunSource(runCtx, session, run, inspectRunSource); err != nil {
			log.Printf("save conversation source context: %v", err)
		}
		liveModel := sessionModel{core: e, sessionID: session.ID, run: run, trackReply: true}
		var bound agent.Model = liveModel
		var auxiliary agent.Model = sessionModel{core: e, sessionID: session.ID, run: run}
		resources, resourcesErr := e.prepareRuntimeResources(root, session, profileSnapshot)
		e.mu.Lock()
		run.profiles = resources.profiles
		e.mu.Unlock()
		hookRules = append(hookRules, resources.hooks...)
		system := basePrompt
		system += "\n" + agent.EnvironmentInstructions(session.CWD, shell)
		if child == nil || !child.profile.SkipProjectInstructions {
			system += loadInstructions(root, session.CWD)
		}
		system += resources.instructions()
		system += "\n\n" + model.SystemPromptDynamicBoundary + "\n\n"
		if session.PlanMode {
			system += "\n\n" + planModeInstructions(session)
		}
		if session.SideChat && child == nil {
			system += "\n\n" + sideChatInstructions
		}
		currentMessage := ""
		tools, toolErr := e.sessionRuntimeTools(session, resources.envFile)
		remote, mcpWarnings, mcpErr := e.loadMCPTools(runCtx, root, session, processEnv)
		remote, skipped := filterMCPToolsForProtocol(remote, target.provider.Protocol)
		mcpWarnings = append(append(resources.warnings, mcpWarnings...), skipped...)
		tools = append(tools, remote...)
		toolErr = errors.Join(resourcesErr, toolErr, mcpErr)
		if len(mcpWarnings) > 0 {
			system += "\nResource warnings:\n" + strings.Join(mcpWarnings, "\n")
		}
		if searchSettings.Enabled {
			tools = append(tools, agent.NewWebSearchTool(&agent.WebSearchConfig{Endpoint: searchSettings.Endpoint, Token: searchSettings.Token}))
		}
		if instructions := e.mcpSessions.Instructions(session.ID); instructions != "" {
			system += "\n\n" + instructions
		}
		if !session.PlanMode {
			tools = append(tools, progress.Tool{})
		}
		if child != nil {
			system += "\n\nSubagent task instructions:\n" + child.profile.Prompt
			system += "\nReturn findings, evidence, and any unfinished work directly to your parent. Do not delegate further."
			if contracts.IsReadOnlySubagent(child.profile.ID) {
				system += "\nRead only. Inspect and report without modifying files, configuration, or external state."
			}
		} else {
			if !session.PlanMode {
				tools = append(tools, e.goalTools(session.ID, run)...)
			}
			if profiles := enabledSubagentProfiles(run.profiles); len(profiles) > 0 {
				tools = append(tools, e.delegationTool(session.ID, run, profiles))
			}
		}
		questionTool := agent.QuestionTool{Ask: func(ctx context.Context, questions []contracts.QuestionPage) ([]contracts.QuestionAnswer, error) {
			e.mu.Lock()
			questionID := id("question")
			request := &contracts.Question{ID: questionID, Pages: questions}
			answer := make(chan []contracts.QuestionAnswer, 1)
			run.answers[questionID] = answer
			messages := e.state.Messages[session.ID]
			foundMessage := false
			for i := range messages {
				if messages[i].ID == currentMessage {
					foundMessage = true
					messages[i].Blocks = append(messages[i].Blocks, contracts.Block{ID: questionID, Kind: "question", Question: request})
				}
			}
			if !foundMessage {
				e.state.Messages[session.ID] = append(messages, contracts.Message{ID: id("message"), SessionID: session.ID, TurnID: run.id, Role: "assistant", CreatedAt: time.Now(), Blocks: []contracts.Block{{ID: questionID, Kind: "question", Question: request}}})
			}
			if index := e.sessionIndex(session.ID); index >= 0 {
				e.state.Sessions[index].Status = contracts.AwaitingInput
			}
			if err := e.persistLocked(session.ID); err != nil {
				delete(run.answers, questionID)
				e.mu.Unlock()
				return nil, err
			}
			e.publishLocked(contracts.Event{Kind: "input.requested", SessionID: session.ID})
			e.mu.Unlock()
			return e.questionWait(ctx, session.ID, run, answer, questionID)
		}}
		tools = append(tools, questionTool)
		if child == nil {
			tools = append(tools, e.readSessionTool(session.ID))
		}
		if child != nil {
			tools = filterSubagentTools(tools, child.profile)
		}
		tools = e.guardTools(tools)
		runErr := toolErr
		_, invokeHook := e.runHookRunner(session, run, hookRules, hookRuntimeOptions{Protocol: target.provider.Protocol, Model: auxiliary, Tools: tools, Warnings: mcpWarnings, EnvFile: resources.envFile, OnceState: onceState})
		e.mu.Lock()
		run.hook = invokeHook
		e.mu.Unlock()
		startupStopped := false
		if child != nil {
			started, startErr := e.subagentStartHook(runCtx, session, child)
			runErr = errors.Join(runErr, startErr)
			startupStopped = started.Continue != nil && !*started.Continue
			if startErr == nil && started.Context != "" {
				contextMessages := []model.Message{{Role: "user", Text: "<system-reminder>\n" + started.Context + "\n</system-reminder>"}}
				history = append(model.CloneMessages(contextMessages), history...)
				e.mu.Lock()
				e.history[session.ID] = append(model.CloneMessages(contextMessages), e.history[session.ID]...)
				e.context[session.ID] = append(model.CloneMessages(contextMessages), e.context[session.ID]...)
				runErr = errors.Join(runErr, e.persistLocked(session.ID))
				e.mu.Unlock()
			}
		}
		if runErr == nil && !startupStopped {
			history, runErr = e.executionImages(session.StorageRootID, history)
		}
		if runErr == nil && !startupStopped {
			runErr = agent.Run(runCtx, agent.Options{
				ToolAllowed: func(name string) bool { return e.mcpSessions.Active(session.ID, name) },
				Hook:        invokeHook, HookSource: hookSource, SkipSessionStart: skipSessionStart,
				CommitPreparedInput: func(input model.Message) error {
					e.mu.Lock()
					defer e.mu.Unlock()
					for i := len(e.history[session.ID]) - 1; i >= 0; i-- {
						if e.history[session.ID][i].UserInput {
							e.history[session.ID][i] = input
							break
						}
					}
					for i := len(e.context[session.ID]) - 1; i >= 0; i-- {
						if e.context[session.ID][i].UserInput {
							e.context[session.ID][i] = input
							break
						}
					}
					return e.persistLocked(session.ID)
				},
				Model: bound, ContextLimits: liveModel.contextLimits,
				Request: model.Request{System: system, History: history, Effort: session.ReasoningLevel},
				CWD:     session.CWD, Tools: tools,
				StoreToolOutput: func(ctx context.Context, text string) (string, error) {
					return e.storeToolOutput(ctx, session, text)
				},
				Record: func(message model.Message) error {
					e.mu.Lock()
					defer e.mu.Unlock()
					history, executionContext := e.history[session.ID], e.context[session.ID]
					e.history[session.ID] = append(e.history[session.ID], message)
					e.context[session.ID] = append(e.context[session.ID], message)
					if message.Role == "user" && len(message.InputIDs) == 1 {
						if err := e.commitSteeringLocked(session.ID, run, message); err != nil {
							e.history[session.ID], e.context[session.ID] = history, executionContext
							return err
						}
						return nil
					}
					if message.Role == "tool" || len(message.Calls) > 0 {
						if err := e.persistLocked(session.ID); err != nil {
							e.history[session.ID], e.context[session.ID] = history, executionContext
							return fmt.Errorf("cannot persist tool execution: %w", err)
						}
						return nil
					}
					if message.UserInput {
						run.sideChatHistory = model.CloneMessages(e.history[session.ID])
						run.sideChatContext = model.CloneMessages(e.context[session.ID])
					}
					e.markSessionDirtyLocked(session.ID)
					// Save nonterminal progress at a bounded cadence. Readers may
					// inspect it during I/O; final settlement uses a read barrier.
					if time.Since(run.lastPersist) < messagePersistInterval {
						return nil
					}
					run.lastPersist = time.Now()
					return e.persistProgressLocked(session.ID)
				},
				ReplaceContext: func(messages []model.Message) error {
					e.mu.Lock()
					defer e.mu.Unlock()
					previous := e.context[session.ID]
					e.context[session.ID] = model.CloneMessages(messages)
					if err := e.persistLocked(session.ID); err != nil {
						e.context[session.ID] = previous
						return err
					}
					return nil
				},
				Pending: func() ([]model.Message, error) {
					e.mu.Lock()
					defer e.mu.Unlock()
					return e.pendingInputsLocked(session.ID)
				},
				Idle: func(ctx context.Context, request model.Request) ([]model.Message, error) {
					if child != nil {
						return nil, nil
					}
					e.mu.Lock()
					defer e.mu.Unlock()
					return e.continueGoalLocked(run), ctx.Err()
				},
				Emit: func(event agent.Event) error {
					return e.applyAgentEvent(session.ID, run.id, &currentMessage, event)
				},
			})
		}
		if runErr != nil {
			cancel()
		}
		e.mu.Lock()
		run.output = finalReply(e.history[session.ID])
		captured := run.replyChanges
		run.replyChanges = nil
		e.mu.Unlock()
		fileChanges := summarizeReplyFiles(captured)
		if child != nil && runErr == nil {
			// Preserve accepted child results before publishing completion.
			// File I/O stays outside the core lock, including after cancellation.
			output, err := agent.PrepareOutput(
				context.WithoutCancel(runCtx),
				func(ctx context.Context, text string) (string, error) {
					return e.storeToolOutput(ctx, session, text)
				},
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
		index := e.sessionIndex(session.ID)
		if index >= 0 {
			e.state.Sessions[index].Status = contracts.Idle
			e.state.Sessions[index].LastOutcome = "completed"
			e.state.Sessions[index].Unread = true
			e.state.Sessions[index].UpdatedAt = time.Now()
			if runErr != nil {
				e.state.Sessions[index].LastOutcome = "failed"
				if errors.Is(runErr, context.Canceled) {
					e.state.Sessions[index].LastOutcome = "interrupted"
				} else {
					e.state.Sessions[index].Status = contracts.Errored
				}
			}
		}
		var attempt *contracts.AutomationRun
		for i := range e.state.Runs {
			r := &e.state.Runs[i]
			if r.ID == run.id {
				// message.stop presets the reason while the run stops. Read it
				// before this settlement overwrites it, so a user stop stays
				// distinguishable from every other cancellation.
				requested := r.FinishReason
				now := time.Now()
				r.FinishedAt = &now
				r.DurationMS = now.Sub(r.StartedAt).Milliseconds()
				r.Status = contracts.RunStatusCompleted
				r.Compacting = false
				r.FinishReason = contracts.FinishReasonStop
				r.OutputFile = run.outputFile
				if runErr != nil {
					r.Status = contracts.RunStatusFailed
					r.FinishReason = contracts.FinishReasonError
					r.Error = runErr.Error()
					if errors.Is(runErr, context.Canceled) {
						r.Status = contracts.RunStatusInterrupted
						r.FinishReason = contracts.FinishReasonCanceled
						if requested == contracts.FinishReasonUserStop {
							r.FinishReason = contracts.FinishReasonUserStop
						}
					}
				}
				attempt = e.settleRunAutomationLocked(r)
			}
		}
		// A correction can be stopped before its first model response. Give
		// its carried changes a reply row so they remain visible after settlement.
		if len(fileChanges) > 0 && run.messageID == "" {
			run.messageID = id("message")
			e.state.Messages[session.ID] = append(e.state.Messages[session.ID], contracts.Message{
				ID: run.messageID, SessionID: session.ID, TurnID: run.id, Role: "assistant", CreatedAt: time.Now(),
			})
		}
		for i := range e.state.Messages[session.ID] {
			message := &e.state.Messages[session.ID][i]
			if message.Streaming {
				message.FinishThinking(time.Now())
			}
			message.Streaming = false
			if message.ID == run.messageID {
				message.FileChanges = fileChanges
			}
			for j := range e.state.Messages[session.ID][i].Blocks {
				tool := e.state.Messages[session.ID][i].Blocks[j].Tool
				if question := e.state.Messages[session.ID][i].Blocks[j].Question; question != nil && e.state.Messages[session.ID][i].TurnID == run.id {
					question.Resolved = true
				}
				if tool != nil && tool.Status == "running" {
					now := time.Now()
					tool.Status = "interrupted"
					tool.FinishedAt = &now
				}
			}
		}
		if index := e.sessionIndex(session.ID); index >= 0 {
			e.state.Sessions[index].ModelRetry = nil
		}
		if runErr != nil && !errors.Is(runErr, context.Canceled) {
			label := "Run failed: "
			detail := runErr.Error()
			if errors.Is(runErr, model.ErrStreamInterrupted) {
				detail = "The model connection closed before the reply finished, and retries did not recover it. Completed tool results are saved; send a message to continue."
			}
			if e.chinese() {
				label = "运行失败："
				if errors.Is(runErr, model.ErrStreamInterrupted) {
					detail = "模型连接在回复完成前断开，重试后仍未恢复。已完成的工具结果已保留，可继续发送消息。"
				}
			}
			message := contracts.Message{ID: id("message"), SessionID: session.ID, TurnID: run.id, Role: "assistant", CreatedAt: time.Now(), Blocks: []contracts.Block{{ID: id("block"), Kind: "error", Text: label + detail}}}
			e.state.Messages[session.ID] = append(e.state.Messages[session.ID], message)
		}
		delete(e.runs, session.ID)
		if child != nil {
			e.finishSubagentLocked(session, run, runErr)
		}
		e.refreshProjectFilesLocked(session.ProjectID)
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
			if index := e.sessionIndex(session.ID); index >= 0 {
				e.state.Sessions[index].Status = contracts.Errored
				e.state.Sessions[index].LastOutcome = "failed"
			}
			if child != nil {
				e.finishSubagentLocked(session, run, runErr)
			}
			e.refreshStatisticsLocked()
		}
		e.publishAutomationSettlementLocked(attempt, persistErr)
		run.err = runErr
		if child != nil {
			e.publishLocked(contracts.Event{Kind: "subagent.finished", SessionID: child.parentSessionID})
			if persistErr == nil && child.background {
				e.resumeAfterTaskLocked(child.parentSessionID, run.goal)
			}
		}
		e.sessionLogf(session, "run.finished run=%q request=%q failed=%t canceled=%t persistence_failed=%t", run.id, requestID, runErr != nil && !errors.Is(runErr, context.Canceled), errors.Is(runErr, context.Canceled), persistErr != nil)
		e.publishLocked(contracts.Event{Kind: "run.finished", SessionID: session.ID, RunID: run.id, RequestID: requestID})
		close(run.done)
		if runErr == nil && persistErr == nil && !e.closed && child == nil {
			if _, err := e.handoffNextQueuedLocked(session.ID); err != nil {
				e.sessionLogf(session, "queue handoff failed: %v", err)
				e.publishLocked(contracts.Event{Kind: "queue.changed", SessionID: session.ID, Text: err.Error()})
			}
		}
	}()
	return nil
}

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
		run.edits[event.Call.ID] = *prepared.before
	}
	if event.Kind == "tool.end" && run != nil {
		delete(run.edits, event.Call.ID)
	}
	return e.applyAgentEventLocked(sessionID, runID, current, event, prepared.changes, plans)
}

func (e *Engine) applyAgentEventLocked(sessionID, runID string, current *string, event agent.Event, changes []contracts.Change, plans []netChangePlan) error {
	if event.Kind == "context.compacting" || event.Kind == "message.start" || event.Kind == "message.retry" {
		for i := len(e.state.Runs) - 1; i >= 0; i-- {
			if e.state.Runs[i].ID == runID {
				wasCompacting := e.state.Runs[i].Compacting
				e.state.Runs[i].Compacting = event.Kind == "context.compacting"
				if event.Kind == "context.compacting" {
					e.state.Runs[i].CompactionDiagnostic = event.Text
				}
				if wasCompacting && !e.state.Runs[i].Compacting {
					e.publishLocked(contracts.Event{Kind: "context.compaction.finished", SessionID: sessionID, RunID: runID})
				}
				break
			}
		}
	}
	if event.Kind == "context.compacting" {
		e.publishLocked(contracts.Event{Kind: "context.compacting", SessionID: sessionID, RunID: runID, Text: event.Text})
		return nil
	}
	messages := e.state.Messages[sessionID]
	switch event.Kind {
	case "message.start":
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
		e.publishLocked(contracts.Event{Kind: "message.changed", SessionID: sessionID, RunID: runID, Message: &message})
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
	switch event.Kind {
	case "message.display":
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
	case "message.retry":
		message.Blocks = nil
		message.Streaming = true
	case "message.delta":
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
			e.publishLocked(contracts.Event{Kind: "message.delta", SessionID: sessionID, RunID: runID, MessageID: message.ID, DeltaAt: at, BlockKind: part.kind, Text: part.text})
		}
		return nil
	case "message.end":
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
	case "tool.start":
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
	case "tool.input.changed":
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
	case "tool.end":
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
	e.publishLocked(contracts.Event{Kind: "message.changed", SessionID: sessionID, RunID: runID, Message: &changed})
	return nil
}
