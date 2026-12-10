package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/mcp"
	"gcode/internal/model"
	"gcode/internal/plugins"
	"gcode/internal/streamtext"
)

// messagePersistInterval bounds how often a running turn rewrites its
// conversation. A host ticker flushes skipped records even while a tool is
// waiting. This is a scheduling interval, not a hard bound on disk latency.
const messagePersistInterval = 2 * time.Second

func (e *Engine) sendLocked(send contracts.SendRequest) error {
	return e.sendWithCheckoutLocked(send, nil, false)
}

// sendWorkflowActorLocked 由工作流运行器驱动实例会话的一轮。实例会话是只读的
// 子代理会话：用户和远程客户端不能往里发消息，但那次运行必须能继续驱动它。
func (e *Engine) sendWorkflowActorLocked(send contracts.SendRequest) error {
	return e.sendWithCheckoutLocked(send, nil, true)
}

func (e *Engine) sendWithCheckoutLocked(send contracts.SendRequest, checkout *checkoutResult, workflowActor bool) error {
	replacing := send.ReplaceMessageID != ""
	teamReference, err := teamReferenceInPrompt(send.Text)
	if err != nil {
		return err
	}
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
		if teamReference != nil && e.unfinishedTeamForLeaderLocked(sessionID) != nil {
			return errors.New("the team leader already has an unfinished team")
		}
		session = e.state.Sessions[index]
		if e.runs[sessionID] == nil && e.hasRecoverableTeamTurnLocked(sessionID) {
			return errors.New("continue the interrupted team turn before sending another message")
		}
		if session.SubagentType != "" && !(workflowActor && session.SubagentType == contracts.SubagentWorkflow) {
			return errors.New("subagent sessions are read-only")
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
	// /workflow 是用户动作：它先按全局模式打开本会话的工作流能力，再把
	// 请求展开成设计提示。命令本身不启动任何运行。
	workflowBody, workflowRequested := workflowCommandText(send.Text)
	if workflowRequested {
		if err := e.workflowActivateSession(&session); err != nil {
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
	case workflowRequested:
		expanded, err := e.expandPromptLocked(promptCWD, workflowBody)
		if err != nil {
			return err
		}
		prompt = workflowCommandPrompt(expanded)
	case checkout != nil && checkout.input != nil:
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
		if len(e.state.Queue) >= 100 {
			return errors.New("session message queue is full")
		}
		e.state.Queue = append(e.state.Queue, contracts.QueuedMessage{ID: id("queue"), RequestID: send.RequestID, SessionID: sessionID, Text: send.Text, Prompt: prompt, Delivery: send.Delivery, Attachments: send.Attachments, ModelID: session.ModelID, ReasoningLevel: session.ReasoningLevel, CreatedAt: time.Now()})
		if err := e.persistLocked(session.ID); err != nil {
			return err
		}
		e.publishLocked(contracts.Event{Kind: "queue.changed", SessionID: sessionID, RequestID: send.RequestID, RunID: run.id})
		e.wakeRunLocked(sessionID)
		return nil
	}
	var message model.Message
	if !workflowRequested && checkout != nil && checkout.input != nil {
		message = *checkout.input
	} else {
		var inputErr error
		message, inputErr = e.inputMessageLocked(prompt, send.Attachments)
		if inputErr != nil {
			return inputErr
		}
	}
	message.SourceText = send.Text
	e.acceptGoalInputLocked(sessionID, session.Goal)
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
	if teamReference != nil {
		messages := e.state.Messages[sessionID]
		if len(messages) == 0 {
			return errors.New("team task message was not recorded")
		}
		if err := e.createReferencedTeamLocked(session, *teamReference, messages[len(messages)-1].ID, teamTaskText(send.Text)); err != nil {
			return err
		}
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
	if goal := session.Goal; goal.Running() {
		message.GoalInputID = goal.InitialInputID
	}
	e.history[session.ID] = append(e.history[session.ID], message)
	e.context[session.ID] = append(e.context[session.ID], message)
}

func (e *Engine) appendUserLocked(sessionID, text string) {
	message := contracts.Message{ID: id("message"), SessionID: sessionID, Role: "user", CreatedAt: time.Now(), Blocks: []contracts.Block{{ID: id("block"), Kind: "text", Text: text}}}
	e.state.Messages[sessionID] = append(e.state.Messages[sessionID], message)
}

func (e *Engine) resolveModel(key string) (model.Provider, model.Model, error) {
	if contracts.IsVirtualModel(key) {
		plan, err := resolveRoute(e.state.VirtualRoutes, e.providers, key, "", nil)
		if err != nil {
			return model.Provider{}, model.Model{}, err
		}
		return plan.current.provider, plan.current.model, nil
	}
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
	if child != nil && !e.pluginComponentAvailable(child.profile.PluginComponentID) {
		return errors.New("plugin subagent is disabled or no longer installed")
	}
	if err := e.ensureSessionDataLocked(session.ID); err != nil {
		return err
	}
	if e.reconcileGoalEffectsLocked(session.ID, session.Goal) {
		e.markSessionDirtyLocked(session.ID)
	}
	teamCalls, teamFinal, err := e.beginTeamTurnLocked(session.ID)
	if err != nil {
		return err
	}
	resumeTeamTurn := e.hasRecoverableTeamTurnLocked(session.ID)
	resumeTeamMessage := e.teamCheckpoints[session.ID].MessageID
	for _, refs := range e.state.RepoRefs {
		if refs.Scope.ProjectID == session.ProjectID && refs.Switching != "" {
			return errors.New("wait for the project's branch switch to finish")
		}
	}
	providers, routes := e.providers, e.state.VirtualRoutes
	if accepted != nil {
		providers, routes = accepted.providers, accepted.routes
	}
	if child != nil {
		providers = child.providers
		if parent := e.runs[child.parentSessionID]; parent != nil {
			routes = parent.routes
		}
	}
	providers, routes = model.CloneProviders(providers), contracts.CloneVirtualRoutes(routes)
	selectionRoutes := routes
	if child != nil && child.teamTaskID != "" {
		selectionRoutes = nil
		if child.teamTaskRoute != nil {
			selectionRoutes = []contracts.VirtualRoute{*child.teamTaskRoute}
		}
	}
	var plan *modelRoute
	var target routeTarget
	var modelDecision contracts.SubagentModelDecision
	if child != nil {
		modelDecision = newSubagentModelDecision(session, selectionRoutes)
		// File and team declarations are portable names, while selections
		// from Settings and authorized dialogue use stable route keys.
		if session.ModelID != "" && session.ModelID != contracts.SubagentInheritModel &&
			!contracts.IsVirtualModel(session.ModelID) && !strings.Contains(session.ModelID, "/") {
			if route, ok := fileSubagentRoute(selectionRoutes, session.ModelID); ok {
				session.ModelID = route.ModelKey()
			} else {
				session.ModelID, session.ReasoningLevel = contracts.SubagentInheritModel, ""
				modelDecision.Reason = routeReasonMissing
			}
		}
	}
	if child != nil && !contracts.IsVirtualModel(session.ModelID) {
		selection := contracts.ModelSelection{ModelID: session.ModelID, Reasoning: session.ReasoningLevel}
		var selectionReason string
		target, selectionReason, err = e.selectConcreteSubagentLocked(selection, providers, child.parentSessionID)
		if selectionReason != "" {
			modelDecision.Reason = selectionReason
		}
		if err == nil {
			session.ModelID = target.key()
		}
	} else {
		plan, target, err = e.selectRunModelLocked(session, providers, selectionRoutes)
		if child != nil && plan != nil && plan.reason != "" {
			modelDecision.Reason = plan.reason
		}
	}
	if err != nil {
		if session.Goal.Running() {
			return errors.Join(errGoalAdmissionModel, err)
		}
		return err
	}
	if plan != nil && accepted != nil && accepted.route != nil && accepted.route.chosen {
		// Background tool results belong to the same accepted user turn.
		plan.current, plan.chosen = accepted.route.current, true
		target = plan.current
	}
	if plan == nil {
		session.ReasoningLevel = model.ReasoningLabel(target.effort)
		if _, err := e.bindModelLocked(target.provider, target.model); err != nil {
			if session.Goal.Running() {
				return errors.Join(errGoalAdmissionModel, err)
			}
			return err
		}
	}
	allowWorkspaceMove := child == nil && accepted == nil && !resumeTeamTurn && session.SubagentType == ""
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
		cancel: cancel, id: id("run"), answers: map[string]chan []contracts.QuestionAnswer{},
		done: make(chan struct{}), subagent: child,
		wake: make(chan struct{}, 1), pending: map[string]contracts.QueuedMessage{},
		selection: contracts.ModelSelection{ModelID: session.ModelID, Reasoning: session.ReasoningLevel},
		profiles:  contracts.EffectiveSubagentProfiles(e.state.Settings.Subagents),
		model:     target.model, route: plan, routes: routes, providers: providers,
		modelDecision: modelDecision,
	}
	e.recordSubagentModelLocked(run, target, "")
	for _, message := range slices.Backward(e.history[session.ID]) {
		if message.UserInput {
			run.teamInput = message.SourceText
			if run.teamInput == "" {
				run.teamInput = message.Text
			}
			break
		}
	}
	if history := e.history[session.ID]; child == nil && accepted == nil && !resumeTeamTurn && len(history) > 0 {
		last := history[len(history)-1]
		if last.UserInput && last.SourceText != "" {
			run.modelIntents = parseSubagentModelIntents(last.SourceText, routes)
		}
	}
	for _, message := range slices.Backward(e.state.Messages[session.ID]) {
		if message.Role == "user" {
			run.teamMessageID = message.ID
			run.replyChanges = startReplyFileChanges(message.FileChanges)
			break
		}
	}
	goalInputID := ""
	if child != nil {
		run.goal = child.goal
		run.goalTodoID = child.goalTodoID
	} else if session.Goal.Running() {
		run.goal = goalScope{session.ID, session.Goal.ID}
		run.goalRevision = session.Goal.Revision
		run.goalRebuilding = e.goalCheckpointLocked(run.goal).OverflowTokens
		goalInputID = session.Goal.InitialInputID
		if ready, _ := e.goalStepsLocked(run.goal, agent.CurrentTodos(e.history[session.ID], goalInputID)); len(ready) != 0 {
			run.goalTodoID = ready[0].ID
		}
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
	if team := e.executingTeamLocked(session.ID); team != nil {
		e.state.Runs[len(e.state.Runs)-1].TeamID = team.ID
	}
	if !e.hasRecoverableTeamTurnLocked(session.ID) {
		e.history[session.ID] = closeInterruptedCalls(e.history[session.ID])
		e.context[session.ID] = closeInterruptedCalls(e.context[session.ID])
	}
	run.sideChatHistory = throughLatestHumanInput(e.history[session.ID])
	run.sideChatContext = throughLatestHumanInput(e.context[session.ID])
	history := model.CloneMessages(e.context[session.ID])
	priorCheckpoint := e.savedTeamCheckpointLocked(session.ID)
	requiredAtStart := []string{session.ID}
	if team := e.executingTeamLocked(session.ID); team != nil {
		if team.SessionID != session.ID {
			requiredAtStart = append(requiredAtStart, team.SessionID)
		}
		if !resumeTeamTurn {
			checkpoint := e.teamCheckpoints[session.ID]
			if checkpoint.TeamID != team.ID {
				checkpoint = teamCheckpoint{TeamID: team.ID, Receipts: checkpoint.Receipts}
			}
			checkpoint.Continue, checkpoint.Final = true, false
			e.setTeamCheckpointLocked(session.ID, checkpoint)
		}
	}
	if err := e.persistLocked(requiredAtStart...); err != nil {
		delete(e.runs, session.ID)
		e.state.Sessions[index] = priorSession
		e.state.Runs = e.state.Runs[:priorRunCount]
		e.history[session.ID], e.context[session.ID] = priorHistory, priorContext
		e.sessionDirty = priorDirty
		if priorCheckpoint != nil {
			e.setTeamCheckpointLocked(session.ID, *priorCheckpoint)
		} else {
			delete(e.teamCheckpoints, session.ID)
		}
		cancel()
		return err
	}
	if child == nil {
		if e.taskModels == nil {
			e.taskModels = make(map[string]taskModel)
		}
		e.taskModels[session.ID] = taskModel{selection: run.selection, providers: run.providers, routes: run.routes, route: run.route}
	}
	e.sessionLogf(session, "run.started run=%q request=%q", run.id, requestID)
	e.publishLocked(contracts.Event{Kind: "run.started", SessionID: session.ID, RunID: run.id, RequestID: requestID})
	root := e.storage.ConfigDirectory()
	hookRules := contracts.CloneHookRules(e.state.Settings.Hooks)
	configSnapshot := clonePluginConfig(e.pluginConfig)
	profileSnapshot := contracts.CloneSubagentProfiles(e.state.Settings.Subagents)
	searchSettings := e.state.Settings.General.WebSearch
	memoryEnabled := e.state.Settings.Personalization.MemoryEnabled && child == nil
	hierarchicalContext := e.state.Settings.General.HierarchicalContext
	var contextMemory agent.ContextMemory
	if hierarchicalContext {
		contextMemory = agent.CloneContextMemory(e.contextMemories[session.ID])
	}
	memoryDir := memoryDirectory(e.storage.ConfigDirectory(), session.CWD)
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
		if session.TeamID == "" {
			defer e.signalSubagentStarted(child)
		}
		if err := e.refreshRunSource(runCtx, session, run, inspectRunSource); err != nil {
			log.Printf("save conversation source context: %v", err)
		}
		liveModel := sessionModel{core: e, sessionID: session.ID, run: run, trackReply: true}
		var bound agent.Model = liveModel
		var auxiliary agent.Model = sessionModel{core: e, sessionID: session.ID, run: run}
		if run.goal.id != "" {
			bound = goalModel{inner: bound, core: e, scope: run.goal, sessionID: session.ID}
			auxiliary = goalModel{inner: auxiliary, core: e, scope: run.goal, sessionID: session.ID}
			if child == nil {
				stopHeartbeat := e.startGoalHeartbeat(runCtx, run.goal)
				defer stopHeartbeat()
			}
		}
		var bundles []plugins.Bundle
		var resourcesErr error
		if child != nil {
			bundles = e.plugins.RefreshRuntimeBundles(child.plugins)
		} else {
			bundles, resourcesErr = e.plugins.Bundles()
		}
		resources, err := e.prepareRuntimeResources(root, session, bundles, configSnapshot, profileSnapshot)
		if resourcesErr == nil {
			resourcesErr = err
		}
		e.mu.Lock()
		run.plugins = bundles
		run.profiles = resources.profiles
		e.mu.Unlock()
		hookRules = append(hookRules, resources.hooks...)
		if child != nil {
			hookRules = append(hookRules, contracts.CloneHookRules(child.skillScope.hooks)...)
		}
		system := basePrompt
		system += "\n" + agent.EnvironmentInstructions(session.CWD)
		if child == nil || !child.profile.SkipProjectInstructions {
			system += loadInstructions(root, session.CWD)
		}
		system += resources.instructions()
		var memoryRoot *os.Root
		if memoryEnabled {
			var err error
			memoryRoot, err = openMemoryRoot(root, session.CWD)
			if err != nil {
				log.Printf("open project memory: %v", err)
				memoryEnabled = false
			} else {
				defer memoryRoot.Close()
				system += "\n\n" + memorySection(memoryRoot.Name())
			}
		}
		// Everything above is stable for the session and worth caching; what
		// follows depends on the request (side chat framing, MCP discovery
		// results, subagent identity). The marker lets model adapters put a
		// prompt-cache breakpoint at the seam instead of re-paying the whole
		// instruction block on every request.
		system += "\n\n" + model.SystemPromptDynamicBoundary + "\n\n"
		if session.SideChat && child == nil {
			system += "\n\n" + sideChatInstructions
		}
		currentMessage := ""
		if len(teamCalls) != 0 {
			currentMessage = resumeTeamMessage
			if currentMessage == "" {
				_ = e.applyAgentEvent(session.ID, run.id, &currentMessage, agent.Event{Kind: "message.start"})
			}
		}
		var tools []agent.Tool
		closeTools := func() {}
		var toolErr error
		var mcpWarnings []string
		if child != nil && contracts.IsReadOnlySubagent(child.profile.ID) {
			tools = readOnlyTools()
		} else {
			tools, closeTools, mcpWarnings, toolErr = loadRunTools(runCtx, root, session.CWD, processEnv)
		}
		defer closeTools()
		if toolErr == nil {
			toolErr = resourcesErr
		}
		runtimeTools, runtimeToolsErr := e.sessionRuntimeTools(session, resources.envFile)
		if toolErr == nil {
			toolErr = runtimeToolsErr
		}
		if child != nil && contracts.IsReadOnlySubagent(child.profile.ID) {
			runtimeTools = readOnlyTools()
		}
		for _, tool := range tools {
			if strings.HasPrefix(tool.Definition().Name, "mcp__") {
				runtimeTools = append(runtimeTools, tool)
			}
		}
		tools = runtimeTools
		if memoryRoot != nil {
			tools = agent.ScopeMemoryWrites(tools, memoryRoot)
		}
		if child == nil && isExplicitTeamCreatorCommand(run.teamInput) {
			if session.ProjectID == "" {
				system += "\nThis conversation has no project. If the user wants project scope, ask them to open a project conversation. Use global scope only if requested."
			}
			teamRoot, err := openTeamTemplateWriteRoot(root)
			if err != nil {
				system += "\nCould not open the host's global team template directory: " + err.Error()
			} else {
				defer teamRoot.Close()
				tools = agent.ScopeResourceWrites(tools, teamRoot)
			}
		}
		// Add optional tools after selecting the session-owned runtime set.
		// Search credentials remain independent of the model provider.
		if toolErr == nil && searchSettings.Enabled && (child == nil || !contracts.IsReadOnlySubagent(child.profile.ID)) {
			tools = append(tools, agent.NewWebSearchTool(&agent.WebSearchConfig{Endpoint: searchSettings.Endpoint, Token: searchSettings.Token}))
		}
		var pluginClients []*mcp.Client
		defer func() {
			for _, client := range pluginClients {
				_ = client.Close()
			}
		}()
		if child == nil || !contracts.IsReadOnlySubagent(child.profile.ID) {
			for _, config := range resources.mcp {
				if !e.pluginComponentAvailable(config.componentID) {
					continue
				}
				client, connectErr := connectMCP(runCtx, mcpProcessEnvironment(config.Config, processEnv), session.CWD)
				if connectErr == nil {
					var remote []mcp.RemoteTool
					listCtx, finish := context.WithTimeout(runCtx, 20*time.Second)
					remote, connectErr = client.Tools(listCtx)
					finish()
					mcpWarnings = append(mcpWarnings, mcpDiscoveryWarnings(client)...)
					if connectErr == nil {
						pluginClients = append(pluginClients, client)
						for _, tool := range remote {
							tools = append(tools, e.pluginMCPTool(tool, config))
						}
					} else {
						_ = client.Close()
					}
				}
				if connectErr != nil {
					system += "\nPlugin MCP unavailable (" + config.Name + "): " + connectErr.Error()
				}
			}
		}
		if len(mcpWarnings) > 0 {
			system += "\nMCP discovery and protocol limitations:\n" + strings.Join(mcpWarnings, "\n")
		}
		if child != nil {
			system += "\n\nSubagent task instructions:\n" + child.profile.Prompt
			system += e.preloadedSubagentSkills(resources, session, child.profile)
			if session.TeamID != "" {
				system += "\nYou are a team member. Check TeamTask for your assignment and its dependencies. Use SendMessage for coordination. Report evidence and mark the task complete only when done."
			} else {
				system += "\nYou are a subagent. Return a concise result with key findings, evidence, " +
					"relevant file paths and unfinished work directly in your final reply; you cannot delegate further. " +
					"Do not create report or summary files merely to return your answer. " +
					"The host preserves oversized final replies and delivers a preview with the full output path to your parent."
			}
		} else {
			tools = append(tools, e.goalReadTool(goalScope{session.ID, run.goal.id}))
			if run.goal.id == "" && (session.Goal == nil || session.Goal.Status == contracts.GoalComplete) {
				tools = append(tools, e.goalCreateTool(session.ID, run))
			}
			if profiles := enabledSubagentProfiles(run.profiles); len(profiles) > 0 {
				tools = append(tools, e.delegationTool(session.ID, run, profiles))
			}
			if run.goal.id != "" {
				system += "\n\n" + goalContinuation(session.Goal)
				for i, tool := range tools {
					if tool.Definition().Name == "TodoWrite" {
						tools[i] = agent.GoalTodoTool()
					}
				}
			}
		}
		questionTool := agent.QuestionTool{Ask: func(ctx context.Context, questions []contracts.QuestionPage) ([]contracts.QuestionAnswer, error) {
			e.mu.Lock()
			if saved := e.teamCheckpoints[session.ID].QuestionID; saved != "" {
				if question := e.lookupTeamQuestionLocked(session.ID, saved); question != nil {
					if question.Resolved {
						value := contracts.CloneQuestionAnswers(question.Answers)
						e.mu.Unlock()
						return value, nil
					}
					answer := make(chan []contracts.QuestionAnswer, 1)
					run.answers[saved] = answer
					if index := e.sessionIndex(session.ID); index >= 0 {
						e.state.Sessions[index].Status = contracts.AwaitingInput
					}
					e.publishLocked(contracts.Event{Kind: "input.requested", SessionID: session.ID})
					e.mu.Unlock()
					return e.teamQuestionWait(ctx, session.ID, run, answer, saved)
				}
			}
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
			e.saveTeamQuestionLocked(session.ID, questionID)
			if err := e.persistLocked(session.ID); err != nil {
				delete(run.answers, questionID)
				e.mu.Unlock()
				return nil, err
			}
			e.publishLocked(contracts.Event{Kind: "input.requested", SessionID: session.ID})
			e.mu.Unlock()
			return e.teamQuestionWait(ctx, session.ID, run, answer, questionID)
		}}
		if run.goal.id != "" && child == nil {
			questionTool.Defer = func(ctx context.Context, pages []contracts.QuestionPage) (string, error) {
				return e.deferGoalQuestion(ctx, run, pages)
			}
		}
		tools = append(tools, questionTool)
		if child != nil {
			tools = filterSubagentTools(tools, child.profile)
		}
		tools = e.guardTools(tools)
		runErr := toolErr
		hooks, invokeHook := e.runHookRunner(session, run, hookRules, hookRuntimeOptions{Model: auxiliary, Tools: tools, Warnings: mcpWarnings, EnvFile: resources.envFile, OnceState: onceState})
		e.mu.Lock()
		run.hook = invokeHook
		e.mu.Unlock()
		var skillCleanups []func()
		var skillMu sync.Mutex
		activeSkills := map[string]bool{}
		skillDenials := map[string][]string{}
		var inheritedDenials []string
		if child != nil {
			inheritedDenials = slices.Clone(child.skillScope.disallowed)
		}
		defer func() {
			for _, cleanup := range skillCleanups {
				cleanup()
			}
		}()
		activateSkill := func(skill runtimeSkill) (func(), error) {
			skillMu.Lock()
			defer skillMu.Unlock()
			if activeSkills[skill.name] {
				return nil, nil
			}
			rules := skill.hookRules()
			cleanup, err := hooks.PushRules(rules)
			if err != nil {
				return nil, err
			}
			skillDenials[skill.name] = slices.Clone(skill.component.Metadata.DisallowedTools)
			activeSkills[skill.name] = true
			if skill.component.Metadata.Context != "fork" {
				skillCleanups = append(skillCleanups, cleanup)
				return nil, nil
			}
			return func() {
				skillMu.Lock()
				defer skillMu.Unlock()
				cleanup()
				delete(activeSkills, skill.name)
				delete(skillDenials, skill.name)
			}, nil
		}
		toolAllowed := func(name string) bool {
			if child != nil {
				if session.TeamID != "" && (name == "TeamTask" || name == "SendMessage" || name == "AskUserQuestion") {
					return true
				}
				if contracts.IsReadOnlySubagent(child.profile.ID) &&
					!slices.Contains([]string{"Read", "ListDirectory", "Glob", "Grep"}, name) {
					return false
				}
				if len(child.profile.Tools) > 0 && !matchesSubagentTool(child.profile.Tools, name) {
					return false
				}
				if deniedSubagentTool(child.profile.DisallowedTools, name) {
					return false
				}
			}
			skillMu.Lock()
			defer skillMu.Unlock()
			if deniedSubagentTool(inheritedDenials, name) {
				return false
			}
			for _, denied := range skillDenials {
				if deniedSubagentTool(denied, name) {
					return false
				}
			}
			return true
		}
		run.toolAllowed = toolAllowed
		tools = append(tools, e.guardTool(e.runtimeSkillTool(session, run, resources, invokeHook, activateSkill)))
		if child == nil {
			tools = append(tools, e.guardTool(e.readSessionTool(session.ID)))
		}
		if child != nil {
			tools = filterSubagentTools(tools, child.profile)
		}
		tools = e.teamTools(session, run, tools)
		system += e.teamPrompt(session.ID, run)
		if session.TeamID != "" && !slices.ContainsFunc(tools, func(tool agent.Tool) bool {
			return tool.Definition().Name == "AskUserQuestion"
		}) {
			tools = append(tools, e.guardTool(questionTool))
		}
		if runErr == nil {
			tools, runErr = e.teamMemberTools(session, tools, teamCalls, resources.profiles)
		}
		startupStopped := false
		if child != nil && session.TeamID == "" {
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
		if memoryEnabled && runErr == nil {
			if index := loadMemoryIndex(memoryDir); index != "" {
				e.mu.Lock()
				// The map is shared by all sessions, even when this run is
				// the only writer of its own conversation.
				if !hasMemoryIndex(e.history[session.ID]) {
					contextMessages := []model.Message{memoryContextMessage(index)}
					history = append(model.CloneMessages(contextMessages), history...)
					e.history[session.ID] = append(model.CloneMessages(contextMessages), e.history[session.ID]...)
					e.context[session.ID] = append(model.CloneMessages(contextMessages), e.context[session.ID]...)
					runErr = errors.Join(runErr, e.persistLocked(session.ID))
				}
				e.mu.Unlock()
			}
		}
		if runErr == nil && !startupStopped {
			history, runErr = e.executionImages(session.StorageRootID, history)
		}
		if runErr == nil && !startupStopped && run.goal.id != "" && child == nil && session.Goal.Phase == contracts.GoalVerifying {
			_, runErr = e.goalIdle(runCtx, run, auxiliary, model.Request{History: history})
			// A verifier-only run leaves work for the next worker admission.
			e.mu.Lock()
			if goal := e.goalLocked(run.goal); goal.Running() && goal.Phase == contracts.GoalWorking && run.nextInput == nil {
				goal.Phase = contracts.GoalQueued
			}
			e.mu.Unlock()
		} else if runErr == nil && !startupStopped {
			var memory *agent.ContextMemory
			if hierarchicalContext {
				memory = &contextMemory
			}
			runErr = agent.Run(runCtx, agent.Options{
				VerifyPriorUsage: func(prefix []model.Message, anchor model.ContextUsage) bool {
					trajectory, err := e.ReadModelTrajectory(runCtx, session.ID)
					if err != nil {
						return false
					}
					e.mu.Lock()
					_, provider, selected, selectionErr := liveModel.selectionLocked()
					settings := e.state.Settings.Privacy.Clone()
					e.mu.Unlock()
					if selectionErr != nil {
						return false
					}
					for i := len(trajectory.Records) - 1; i >= 0; i-- {
						r := trajectory.Records[i]
						if r.Source != "main" || r.ContextChange == "summary" || r.Error != "" || r.Response == nil || !r.Response.Usage.Known {
							continue
						}
						if r.Protocol != model.Chat || !r.Request.MatchesTarget(provider, selected) || r.Response.Usage.Input != anchor.InputTokens || r.Response.Usage.Output != anchor.OutputTokens {
							continue
						}
						if r.Request.MatchesChatHistory(runCtx, prefix, settings) {
							return true
						}
					}
					return false
				},
				Memory: memory,
				ReplaceMemory: func(messages []model.Message, state agent.ContextMemory) error {
					e.mu.Lock()
					defer e.mu.Unlock()
					return e.replaceContextMemoryLocked(session.ID, messages, state)
				},
				ToolAllowed: toolAllowed,
				Hook:        invokeHook, HookSource: hookSource, SkipSessionStart: skipSessionStart,
				PrepareInput: func(ctx context.Context, input model.Message) (model.Message, error) {
					return e.prepareRuntimeInput(ctx, input, session, run, resources, invokeHook, activateSkill)
				},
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
				ResumeCalls: teamCalls, ResumeFinal: teamFinal, ResumeTurn: resumeTeamTurn,
				BeforeTool: func(ctx context.Context, call model.Call) (context.Context, func(), error) {
					if run.goal.id != "" {
						e.mu.Lock()
						err := e.checkpointGoalToolLocked(session, run, call, json.RawMessage(call.Arguments), len(hookRules) != 0)
						e.mu.Unlock()
						if err != nil {
							return ctx, nil, err
						}
					}
					if call.Name == "AskUserQuestion" && run.goal.id != "" {
						ctx = context.WithValue(ctx, goalQuestionCallKey{}, call.ID)
					}
					return e.beforeTeamTool(ctx, session, run, call, len(hookRules) != 0)
				},
				ValidateTool: func(ctx context.Context, call model.Call, raw json.RawMessage) error {
					if run.goal.id != "" && string(raw) != call.Arguments {
						e.mu.Lock()
						err := e.checkpointGoalToolLocked(session, run, call, raw, true)
						e.mu.Unlock()
						if err != nil {
							return err
						}
					}
					return e.validateTeamTool(ctx, session, call, raw)
				},
				Checkpointing: func() bool {
					e.mu.Lock()
					defer e.mu.Unlock()
					return run.goal.id != "" || run.teamIntent || run.teamAuthorized || e.executingTeamLocked(session.ID) != nil
				},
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
					rollbackReceipt := e.stageGoalReceiptLocked(session.ID, run, message)
					handled, err := e.recordTeamExecutionLocked(session.ID, currentMessage, message)
					if !handled && rollbackReceipt != nil {
						err = e.persistLocked(session.ID, run.goal.sessionID)
						handled = true
					}
					if handled {
						if err != nil {
							e.history[session.ID], e.context[session.ID] = history, executionContext
							if rollbackReceipt != nil {
								rollbackReceipt()
								err = errors.Join(agent.ErrToolCheckpoint, err)
							}
						}
						return err
					}
					if message.UserInput {
						if run.goal.id != "" {
							e.resetGoalAttemptsLocked(run.goal)
						}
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
				Pending: func(idle bool) []model.Message {
					e.mu.Lock()
					defer e.mu.Unlock()
					if run.teamAuthorized {
						if messages := e.pendingTeamMessageLocked(session.ID); len(messages) != 0 {
							return messages
						}
					}
					return e.drainPendingLocked(session.ID, idle)
				},
				BeforeStep: func(ctx context.Context, idle bool) (bool, error) {
					if run.goal.id != "" {
						proceed, err := e.goalBeforeStep(ctx, run)
						if !proceed || err != nil {
							if !proceed && err == nil && child != nil {
								err = errGoalHalted
							}
							return proceed, err
						}
					}
					e.mu.Lock()
					handoff := e.handoffUserInputLocked(session.ID, run, idle)
					e.mu.Unlock()
					if handoff {
						return false, ctx.Err()
					}
					return true, nil
				},
				Idle: func(ctx context.Context, request model.Request) ([]model.Message, error) {
					if run.goal.id == "" || child != nil {
						return nil, nil
					}
					return e.goalIdle(ctx, run, auxiliary, request)
				},
				IdleAfterTools: func() bool {
					e.mu.Lock()
					defer e.mu.Unlock()
					return run.goal.id != "" && run.subagent == nil && run.goalQuietTools >= 8
				},
				GoalInputID: goalInputID,
				Emit: func(event agent.Event) error {
					return e.applyAgentEvent(session.ID, run.id, &currentMessage, event)
				},
			})
		}
		if runErr != nil {
			cancel()
		}
		if errors.Is(runErr, errGoalHalted) {
			runErr = context.Canceled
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
		if run.goal.id != "" && child == nil {
			e.restoreGoalInputsLocked(session.ID, run)
			if goal := e.goalLocked(run.goal); goal != nil {
				settleGoalTime(goal, time.Now())
				if run.rejectedGoalInput && goal.Running() {
					goal.Phase = contracts.GoalQueued
				} else if run.nextInput == nil && !e.recoverGoalContextLocked(session.ID, run, goal, runErr, time.Now()) {
					e.settleGoalRunLocked(session.ID, goal, runErr, time.Now())
				}
			}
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
			goal := e.state.Sessions[index].Goal
			if run.goal.sessionID == session.ID && goal != nil && goal.Status == contracts.GoalActive && goal.Phase == contracts.GoalWaiting && goal.Wait != nil {
				e.state.Sessions[index].Status = contracts.Idle
				if goal.Wait.Kind == contracts.GoalWaitInput && len(e.goalPendingQuestionsLocked(run.goal)) != 0 {
					e.state.Sessions[index].Status = contracts.AwaitingInput
				}
			}
		}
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
			message.Streaming = false
			if message.ID == run.messageID {
				message.FileChanges = fileChanges
			}
			if message.ID == run.teamMessageID && run.messageID != "" {
				message.FileChanges = nil
			}
			for j := range e.state.Messages[session.ID][i].Blocks {
				tool := e.state.Messages[session.ID][i].Blocks[j].Tool
				if question := e.state.Messages[session.ID][i].Blocks[j].Question; question != nil && e.state.Messages[session.ID][i].TurnID == run.id &&
					question.ID != e.teamCheckpoints[session.ID].QuestionID {
					if _, durable := e.goalCheckpointLocked(run.goal).Questions[question.ID]; durable {
						continue
					}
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
			if e.state.Settings.General.Language == "zh-CN" {
				label = "运行失败："
				if errors.Is(runErr, model.ErrStreamInterrupted) {
					detail = "模型连接在回复完成前断开，重试后仍未恢复。已完成的工具结果已保留，可继续发送消息。"
				}
			}
			if goal := e.goalLocked(run.goal); run.goal.sessionID == session.ID && goal != nil &&
				goal.Status == contracts.GoalActive && goal.Phase == contracts.GoalWaiting && goal.Wait != nil && goal.Wait.RetryAt != nil {
				label, detail = "The goal will retry. ", goal.Reason
				if e.state.Settings.General.Language == "zh-CN" {
					label = "目标将自动重试。"
				}
			}
			message := contracts.Message{ID: id("message"), SessionID: session.ID, TurnID: run.id, Role: "assistant", CreatedAt: time.Now(), Blocks: []contracts.Block{{ID: id("block"), Kind: "error", Text: label + detail}}}
			e.state.Messages[session.ID] = append(e.state.Messages[session.ID], message)
		}
		delete(e.runs, session.ID)
		var teamBeforeSettlement *contracts.TeamRun
		teamBeforeCheckpoint := e.savedTeamCheckpointLocked(session.ID)
		requiredSessions := []string{session.ID}
		if team := e.executingTeamLocked(session.ID); team != nil {
			previous := contracts.CloneTeamRun(*team)
			teamBeforeSettlement = &previous
			e.settleTeamLeadLocked(team, session.ID, runErr)
			if team.SessionID != session.ID {
				requiredSessions = append(requiredSessions, team.SessionID)
			}
		}
		e.teamRunSettledLocked(session, run, runErr)
		e.settleTeamCheckpointLocked(session.ID, runErr)
		if child != nil && session.TeamID == "" {
			e.finishSubagentLocked(session, run, runErr)
		}
		e.refreshProjectFilesLocked(session.ProjectID)
		persistErr := e.persistLocked(requiredSessions...)
		if persistErr != nil {
			if child == nil {
				if goal := e.goalLocked(run.goal); goal != nil && goal.Status == contracts.GoalActive {
					now := time.Now()
					next := now.Add(time.Minute)
					waitGoal(goal, now, contracts.GoalWaitStorage, &next, "Cannot store goal progress: "+persistErr.Error())
				}
			}
			if teamBeforeSettlement != nil {
				for i := range e.state.TeamRuns {
					if e.state.TeamRuns[i].ID == teamBeforeSettlement.ID {
						e.state.TeamRuns[i] = *teamBeforeSettlement
						team := &e.state.TeamRuns[i]
						team.Status, team.Reason = "paused", "storage-error: "+persistErr.Error()
						if member := e.teamMemberLocked(team, session.TeamMemberID); member != nil {
							member.Status, member.Reason = "idle", team.Reason
						}
						e.teamChangedLocked(team)
						break
					}
				}
				if teamBeforeCheckpoint != nil {
					e.setTeamCheckpointLocked(session.ID, *teamBeforeCheckpoint)
				}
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
			if child != nil && session.TeamID == "" {
				e.finishSubagentLocked(session, run, runErr)
			}
			e.refreshStatisticsLocked()
		}
		run.err = runErr
		if child != nil && session.TeamID == "" {
			e.publishLocked(contracts.Event{Kind: "subagent.finished", SessionID: child.parentSessionID})
			parentErr := persistErr
			if parentErr == nil {
				parentErr = e.resumeSubagentParentLocked(run)
			}
			e.settlePendingGoalResumeLocked(child.parentSessionID, parentErr)
		}
		goalHandoff := true
		humanOnly := false
		if run.goal.id != "" {
			goal := e.goalLocked(run.goal)
			goalHandoff = goal != nil && (goal.Status == contracts.GoalActive || goal.Status == contracts.GoalComplete)
			humanOnly = goal != nil && goal.Status == contracts.GoalComplete
		}
		nextInput := run.nextInput
		run.nextInput = nil
		nextIndex := -1
		if nextInput != nil {
			nextIndex = slices.IndexFunc(e.state.Queue, func(q contracts.QueuedMessage) bool { return q.ID == nextInput.ID })
		}
		admitted := runErr == nil || run.inputInterrupt && errors.Is(runErr, context.Canceled)
		canHandoff := !e.closed && persistErr == nil && goalHandoff && admitted
		var carry []contracts.ReplyFileChange
		// A steer starts a new execution segment and carries the file summary
		// forward. The saved summary remains available if the handoff fails.
		if canHandoff && nextIndex >= 0 && e.state.Queue[nextIndex].Delivery == "steer" && !run.inputInterrupt && run.messageID != "" {
			carry = fileChanges
			e.setReplyFileChangesLocked(session.ID, run.messageID, nil)
		}
		e.sessionLogf(session, "run.finished run=%q request=%q failed=%t canceled=%t persistence_failed=%t", run.id, requestID, runErr != nil && !errors.Is(runErr, context.Canceled), errors.Is(runErr, context.Canceled), persistErr != nil)
		e.publishLocked(contracts.Event{Kind: "run.finished", SessionID: session.ID, RunID: run.id, RequestID: requestID})
		close(run.done)
		handoffErr := persistErr
		if nextIndex >= 0 {
			if canHandoff {
				handoffErr = e.handoffQueuedLocked(nextIndex, carry)
				if handoffErr != nil && len(carry) > 0 {
					e.setReplyFileChangesLocked(session.ID, run.messageID, carry)
					_ = e.persistLocked(session.ID)
				}
			}
			if !canHandoff || handoffErr != nil {
				e.publishLocked(contracts.Event{Kind: "queue.changed", SessionID: session.ID})
			}
		} else if runErr == nil && persistErr == nil && !e.closed && goalHandoff {
			// A message can arrive after the final idle drain but before the
			// runtime is retired. Hand it to a new run rather than stranding it.
			_, handoffErr = e.handoffNextQueuedLocked(session.ID, humanOnly)
		}
		if handoffErr == nil && !e.closed && e.runs[session.ID] == nil {
			handoffErr = e.handoffWorkflowResultLocked(session.ID)
		}
		e.settlePendingGoalResumeLocked(session.ID, handoffErr)
		if persistErr == nil && !e.closed {
			e.scheduleTeamsLocked()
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
		if run.goal.id != "" && run.subagent == nil {
			e.observeGoalToolLocked(run, event)
		}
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
			block := -1
			for i := range message.Blocks {
				if message.Blocks[i].Kind == part.kind {
					block = i
					break
				}
			}
			if block < 0 {
				message.Blocks = append(message.Blocks, contracts.Block{ID: id("block"), Kind: part.kind})
				block = len(message.Blocks) - 1
			}
			if run != nil {
				message.Blocks[block].Text = run.textBlocks[partIndex].Append(message.Blocks[block].Text, part.text)
			} else {
				message.Blocks[block].Text += part.text
			}
			e.publishLocked(contracts.Event{Kind: "message.delta", SessionID: sessionID, RunID: runID, MessageID: message.ID, BlockKind: part.kind, Text: part.text})
		}
		return nil
	case "message.end":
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
				if block.Tool.Kind == contracts.ToolGoalRead && !event.Error {
					goalReadPresentation(block.Tool, event.Data)
				}
				if block.Tool.Kind == contracts.ToolWorkflow && !event.Error {
					workflowToolPresentation(block.Tool, event.Data)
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

func loadInstructions(root, cwd string) string {
	var result strings.Builder
	for _, path := range []string{filepath.Join(root, "AGENTS.md"), filepath.Join(cwd, "AGENTS.md")} {
		data, err := os.ReadFile(path)
		if err == nil && len(data) <= 256<<10 {
			result.WriteString("\n\n")
			result.Write(data)
		}
	}
	return result.String()
}
