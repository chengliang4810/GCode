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
	"reflect"
	"slices"
	"strings"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/reorder"
	"gcode/internal/storage"
)

func (e *Engine) Execute(ctx context.Context, command contracts.Command) (resultErr error) {
	command = command.Clone()
	defer func() {
		if resultErr != nil && command.Kind == "project.create" && command.ProjectCreate != nil {
			log.Printf("project creation failed: path=%q: %v", command.ProjectCreate.Path, resultErr)
		}
	}()
	if err := command.Validate(); err != nil {
		return err
	}
	if command.Kind == "git.refs.load" || command.Kind == "git.ref.switch" {
		return e.gitCommand(ctx, command)
	}
	if command.Kind == "terminal.input" || command.Kind == "terminal.resize" || command.Kind == "terminal.clear" {
		return e.terminalCommand(ctx, command, true)
	}
	if command.Kind == "message.send" && command.Send != nil && command.Send.SessionID == "" && command.Send.Checkout != nil {
		return e.checkoutSend(ctx, command)
	}
	if command.Kind == "session.branch" && command.Checkout != nil {
		return e.branchCheckout(ctx, command)
	}
	if command.Kind == "background.install" || command.Kind == "background.adjust" || command.Kind == "background.remove" {
		return e.updateBackground(ctx, command)
	}
	if command.Kind == "task.stop" {
		e.mu.Lock()
		defer e.mu.Unlock()
		if err := e.checkLocked(ctx); err != nil {
			return err
		}
		if owner := e.sessionTools[command.SessionID]; owner != nil {
			return owner.tasks.Stop(command.ID)
		}
		return errors.New("background task not found")
	}
	if command.Kind == "attachment.release" {
		return e.releaseAttachment(ctx, command.ID)
	}
	return e.executeCommand(ctx, command, nil)
}

func (e *Engine) executeCommand(ctx context.Context, command contracts.Command, checkout *checkoutResult) (resultErr error) {
	e.mu.Lock()
	var outsideLock []func()
	defer func() {
		// Joined workers may call back into the Engine.
		e.evictIdleSessionsLocked()
		e.mu.Unlock()
		for _, cleanup := range outsideLock {
			cleanup()
		}
	}()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	if command.Kind == "settings.update" && command.Settings != nil && command.Settings.Revision != e.state.Settings.Revision {
		return contracts.ErrSettingsChanged
	}
	if strings.HasPrefix(command.Kind, "plugins.") {
		return e.startPluginOperationLocked(command)
	}
	if strings.HasPrefix(command.Kind, "privacy.model.") {
		return e.privacyModelCommandLocked(command)
	}
	if strings.HasPrefix(command.Kind, "team.") {
		return e.executeTeamCommandLocked(command)
	}
	if checkout != nil {
		found := false
		for _, project := range e.state.Projects {
			if project.ID == checkout.projectID && project.Path == checkout.projectPath {
				found = true
			}
		}
		if !found {
			return errors.New("the project changed while preparing the checkout")
		}
	}
	affectedSession := command.SessionID
	if command.Send != nil && command.Send.SessionID != "" {
		affectedSession = command.Send.SessionID
	}
	if command.Session != nil {
		affectedSession = command.Session.ID
	}
	if affectedSession == "" && strings.HasPrefix(command.Kind, "session.") && e.sessionIndex(command.ID) >= 0 && command.Kind != "session.delete" {
		affectedSession = command.ID
	}
	if affectedSession == "" && strings.HasPrefix(command.Kind, "queue.") {
		id := command.ID
		if command.Reorder != nil {
			id = command.Reorder.SourceID
		}
		if index := e.queuedIndexLocked(id, ""); index >= 0 {
			affectedSession = e.state.Queue[index].SessionID
		}
	}
	// Load before taking the transaction snapshot. Failed validation must not
	// leave a loaded flag paired with rolled-back, empty execution history.
	if affectedSession != "" {
		if err := e.ensureSessionDataLocked(affectedSession); err != nil {
			e.publishLocked(contracts.Event{Kind: "storage.unavailable", SessionID: affectedSession})
			return err
		}
	}
	before := contracts.CloneSnapshot(e.state)
	fileSubagentsMayChange := command.Kind == "settings.update" && command.Settings != nil &&
		len(e.state.UserResources.FileAgents) > 0 &&
		!sameSubagentProfiles(before.Settings.Subagents, command.Settings.Subagents)
	var fileSubagentsBefore []contracts.SubagentProfile
	if fileSubagentsMayChange {
		fileSubagentsBefore = e.fileSubagentProjectionLocked()
	}
	providers := slices.Clone(e.providers)
	taskModels := maps.Clone(e.taskModels)
	history, executionContext := maps.Clone(e.history), maps.Clone(e.context)
	memories := maps.Clone(e.contextMemories)
	hashes, records, loaded := maps.Clone(e.sessionHashes), maps.Clone(e.sessionRecords), maps.Clone(e.loadedSessions)
	dirty := maps.Clone(e.sessionDirty)
	checkpoints := maps.Clone(e.teamCheckpoints)
	goalCheckpoints := maps.Clone(e.goalCheckpoints)
	var answerChannel chan []contracts.QuestionAnswer
	var answerOwner *activeRun
	// A deleted conversation keeps its stored body until the index commit
	// succeeds, so a failed delete leaves the conversation intact.
	var deleted sessionCleanup
	// createdSession is the row a create branch just prepended: the frame names it
	// so the patch can address that one entry instead of the whole section.
	var createdSession string
	var wokenGoals []string
	var archivedGoal goalScope
	requiredSessions := []string{affectedSession}
	defer func() {
		if resultErr != nil {
			for _, session := range e.state.Sessions {
				if !loaded[session.ID] && e.loadedSessions[session.ID] && !slices.ContainsFunc(before.Sessions, func(previous contracts.Session) bool { return previous.ID == session.ID }) {
					e.releaseEmptySessionDirectories(session)
				}
			}
			storageErrors := map[string]string{}
			for _, session := range e.state.Sessions {
				if session.StorageError != "" {
					storageErrors[session.ID] = session.StorageError
				}
			}
			e.state, e.providers, e.history, e.context = before, providers, history, executionContext
			e.contextMemories = memories
			e.taskModels = taskModels
			e.sessionHashes, e.sessionRecords, e.loadedSessions = hashes, records, loaded
			e.sessionDirty = dirty
			e.teamCheckpoints = checkpoints
			e.goalCheckpoints = goalCheckpoints
			for i := range e.state.Sessions {
				if message := storageErrors[e.state.Sessions[i].ID]; message != "" {
					e.state.Sessions[i].StorageError = message
				}
			}
			if len(storageErrors) > 0 {
				e.publishLocked(contracts.Event{Kind: "storage.unavailable", SessionID: affectedSession})
			}
		}
	}()
	switch command.Kind {
	case "automation.save", "automation.toggle", "automation.delete", "automation.run", "automation.fire":
		return e.automationCommandLocked(command)
	case "workflow.run", "workflow.launch", "workflow.stop", "workflow.retune", "workflow.resolve", "workflow.fill", "workflow.save", "workflow.delete", "workflow.resume":
		return e.workflowCommandLocked(command)
	case "provider.test":
		return e.startModelCheckLocked(command.ID)
	case "provider.models.fetch":
		return e.startModelFetchLocked(command.ID)
	case "resource.skill.preview":
		return e.previewSkillImportLocked(command)
	case "resource.refresh", "resource.fileAgents.list", "resource.skill.save", "resource.skill.import", "resource.skill.delete", "resource.skill.toggle",
		"resource.command.save", "resource.command.delete", "resource.command.toggle",
		"resource.global-skill.toggle", "resource.global-skills.toggle",
		"resource.global-agent.toggle", "resource.global-agents.toggle",
		"resource.mcp.save", "resource.mcp.delete", "resource.mcp.toggle", "resource.mcp.test":
		return e.resourceCommandLocked(command)
	case "goal.set", "goal.replace", "goal.edit", "goal.pause", "goal.resume", "goal.clear":
		err := e.goalCommandLocked(command)
		if index := e.sessionIndex(command.SessionID); index >= 0 {
			e.sessionLogf(e.state.Sessions[index], "goal.action kind=%q goal=%q request=%q failed=%t", command.Kind, command.ID, command.RequestID, err != nil)
		}
		return err
	case "terminal.create":
		return e.createTerminalLocked(command)
	case "terminal.close":
		cleanup, err := e.closeTerminalLocked(command.ID)
		if cleanup != nil {
			e.wg.Add(1)
			outsideLock = append(outsideLock, func() {
				defer e.wg.Done()
				cleanup()
			})
		}
		return err
	case "message.send":
		if command.Send == nil {
			return errors.New("send payload is required")
		}
		send := *command.Send
		if send.ProjectID == "" {
			send.ProjectID = command.ProjectID
		}
		return e.sendWithCheckoutLocked(send, checkout, false)
	case "message.stop":
		if team := e.executingTeamLocked(command.SessionID); team != nil {
			return e.executeTeamCommandLocked(contracts.Command{Kind: "team.pause", Team: &contracts.TeamCommand{TeamID: team.ID}})
		}
		if run := e.runs[command.SessionID]; run != nil {
			if goal := e.goalLocked(run.goal); run.goal.sessionID == command.SessionID && goal.Running() {
				return e.goalCommandLocked(contracts.Command{
					Kind: "goal.pause", SessionID: command.SessionID, ID: goal.ID,
				})
			}
			// A stop is only visible while the run settles. Publish the request
			// on the run record first: the status names the phase and the finish
			// reason survives settlement, so a user stop stays distinguishable
			// from any other cancellation.
			// Context compaction owns its own record settlement and writes no
			// finish reason, so it keeps plain cancellation.
			stopped := false
			if !run.compacting {
				for i := range e.state.Runs {
					record := &e.state.Runs[i]
					if record.ID != run.id {
						continue
					}
					record.FinishReason = contracts.FinishReasonUserStop
					// Automation settlement copies the run status into its own
					// record. A transient phase would settle that record with a
					// status that never ends, so automation runs keep their own
					// status until they finish.
					if !e.automationOwnsRunLocked(*record) {
						record.Status = contracts.RunStatusStopping
						stopped = true
					}
				}
			}
			if stopped {
				// Subscribers must see the request before the run can settle;
				// the lock keeps settlement from interleaving with the mark.
				e.publishLocked(contracts.Event{Kind: "run.stopping", SessionID: command.SessionID})
			}
			run.cancel()
		}
		return nil
	case "message.retry":
		if e.runs[command.SessionID] != nil {
			return errors.New("session is already running")
		}
		index := e.sessionIndex(command.SessionID)
		if index < 0 {
			return errors.New("session not found")
		}
		if e.state.Sessions[index].ManagedExecution() {
			return errors.New("managed execution sessions are read-only")
		}
		if goal := e.state.Sessions[index].Goal; goal != nil && goal.Status == contracts.GoalActive {
			return e.goalCommandLocked(contracts.Command{Kind: "goal.resume", SessionID: command.SessionID, ID: goal.ID, RequestID: command.RequestID})
		}
		history := e.history[command.SessionID]
		if len(history) == 0 || (e.state.Sessions[index].SideChat && !slices.ContainsFunc(history, func(message model.Message) bool {
			return message.UserInput
		})) {
			return errors.New("no execution history to retry")
		}
		return e.startLocked(e.state.Sessions[index], "")
	case "request.answer":
		for _, run := range e.runs {
			if answer := run.answers[command.ID]; answer != nil {
				answerChannel = answer
				answerOwner = run
				break
			}
		}
		if answerChannel == nil || len(answerChannel) != 0 {
			sessionID, err := e.stageGoalAnswerLocked(command)
			if err != nil {
				return err
			}
			if sessionID != "" {
				if err := e.persistLocked(sessionID); err != nil {
					return err
				}
				e.publishLocked(contracts.Event{Kind: "input.answered", SessionID: sessionID})
				e.publishLocked(contracts.Event{Kind: "goal.changed", SessionID: sessionID})
				e.wakeRunLocked(sessionID)
				return nil
			}
			if handled, err := e.answerPausedTeamQuestionLocked(command); handled {
				return err
			}
			return errors.New("question is no longer waiting for an answer")
		}
		foundQuestion := false
		for id, messages := range e.state.Messages {
			for i := range messages {
				for j := range messages[i].Blocks {
					question := messages[i].Blocks[j].Question
					if question != nil && question.ID == command.ID {
						if command.SessionID != "" && command.SessionID != id {
							return errors.New("question belongs to another session")
						}
						if question.Resolved {
							return errors.New("question is no longer waiting for an answer")
						}
						if err := contracts.ValidateQuestionAnswers(question.Pages, command.QuestionAnswers); err != nil {
							return err
						}
						question.Answers = contracts.CloneQuestionAnswers(command.QuestionAnswers)
						question.Resolved = true
						affectedSession = id
						foundQuestion = true
					}
				}
			}
			e.state.Messages[id] = messages
		}
		if !foundQuestion {
			return errors.New("question request not found")
		}
	case "settings.update":
		if command.Settings == nil {
			return errors.New("settings are required")
		}
		if err := command.Settings.Privacy.Validate(); err != nil {
			return err
		}
		if err := contracts.ValidateHookRules(command.Settings.Hooks); err != nil {
			return err
		}
		settings := *command.Settings
		settings.Normalize()
		e.state.Settings = settings
	case "file.open", "file.save", "file.create", "file.rename", "file.delete":
		if err := e.fileCommandLocked(command); err != nil {
			return err
		}
	case "provider.save":
		config := model.CloneProvider(command.Provider.Provider)
		index := -1
		for i, p := range e.providers {
			if p.ID == config.ID {
				index = i
				break
			}
		}
		if expected := command.Provider.BaseVersion; expected != nil {
			currentVersion := ""
			if index >= 0 {
				current := e.providers[index]
				currentVersion = contracts.ProviderConfigurationVersion(current, current.APIKey != "")
			}
			if *expected != currentVersion {
				return contracts.ErrProviderConfigurationChanged
			}
		}
		var removedModels []string
		if index >= 0 {
			removedModels = removedProviderModelKeys(e.providers[index], config)
		}
		if index >= 0 && command.Provider.PreserveKey {
			current := e.providers[index]
			if command.Provider.Remote && current.APIKey != "" &&
				(current.BaseURL != config.BaseURL || current.Protocol != config.Protocol) {
				return errors.New("replace or remove the saved API key before changing the provider address or protocol")
			}
			config.APIKey = current.APIKey
		}
		changed := index < 0 || !reflect.DeepEqual(e.providers[index], config)
		if index < 0 {
			e.providers = append(e.providers, config)
		} else {
			e.providers[index] = config
		}
		e.resetDeletedSubagentModelsLocked(removedModels)
		e.refreshProvidersLocked()
		if changed {
			wokenGoals = e.reconsiderWaitingGoalsLocked(func(modelID string) bool {
				return goalModelUsesProvider(modelID, config.ID)
			})
		}
	case "provider.reorder", "provider.models.reorder":
		if err := e.reorderProvidersLocked(command); err != nil {
			return err
		}
	case "group.reorder":
		groups, err := reorder.Move(e.state.SessionGroups, command.Reorder.SourceID, command.Reorder.TargetID, command.Reorder.After,
			func(group contracts.SessionGroup) string { return group.ID })
		if err != nil {
			return err
		}
		for i := range groups {
			groups[i].Order = i
		}
		e.state.SessionGroups = groups
	case "session.reorder":
		if err := e.reorderSessionLocked(command); err != nil {
			return err
		}
		for _, session := range e.groupMembersLocked(command.Reorder.GroupID) {
			requiredSessions = append(requiredSessions, session.ID)
		}
	case "session.project.reorder":
		ids, err := e.reorderProjectSessionLocked(command.Reorder)
		if err != nil {
			return err
		}
		requiredSessions = append(requiredSessions, ids...)
	case "provider.delete":
		for _, session := range e.state.Sessions {
			if strings.HasPrefix(session.ModelID, command.ID+"/") && e.runs[session.ID] != nil {
				return errors.New("stop this provider's active sessions before removing it")
			}
		}
		var removedModels []string
		for _, provider := range e.providers {
			if provider.ID != command.ID {
				continue
			}
			for _, configured := range provider.Models {
				removedModels = append(removedModels, provider.ID+"/"+configured.ID)
			}
		}
		e.providers = slices.DeleteFunc(e.providers, func(p model.Provider) bool { return p.ID == command.ID })
		e.resetDeletedSubagentModelsLocked(removedModels)
		e.refreshProvidersLocked()
	case "storage.change":
		if err := e.withStateUnlocked(false, func() error { return e.storage.RequestDirectory(command.Path) }); err != nil {
			return err
		}
		e.refreshStorageLocked()
		e.publishLocked(contracts.Event{Kind: "storage.changed"})
		return nil
	case "session.storage.retry":
		if err := e.ensureSessionDataLocked(command.SessionID); err != nil {
			return err
		}
	case "project.create":
		if command.ProjectCreate == nil {
			return errors.New("project is required")
		}
		create := command.ProjectCreate
		path, err := filepath.Abs(create.Path)
		if err != nil {
			return err
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errors.New("choose a project directory")
		}
		for _, project := range e.state.Projects {
			if project.Path == path {
				return errors.New("project already exists")
			}
		}
		name := strings.TrimSpace(create.Name)
		if name == "" {
			name = filepath.Base(path)
		}
		e.state.Projects = append(e.state.Projects, contracts.Project{ID: id("project"), Name: name, Path: path, DeviceID: "local", Icon: "folder", FilesState: contracts.LoadLoading})
	case "project.rename":
		i := slices.IndexFunc(e.state.Projects, func(p contracts.Project) bool { return p.ID == command.ID })
		if i < 0 {
			return errors.New("project not found")
		}
		e.state.Projects[i].Name = strings.TrimSpace(command.Name)
	case "project.delete":
		e.state.Projects = slices.DeleteFunc(e.state.Projects, func(p contracts.Project) bool { return p.ID == command.ID })
		e.state.Files = slices.DeleteFunc(e.state.Files, func(f contracts.File) bool { return f.ProjectID == command.ID })
	case "project.files.refresh":
		if !slices.ContainsFunc(e.state.Projects, func(p contracts.Project) bool { return p.ID == command.ID }) {
			return errors.New("project not found")
		}
	case "session.create":
		for _, session := range e.state.Sessions {
			if command.RequestID != "" && session.CreationRequestID == command.RequestID {
				return nil
			}
		}
		session, err := e.newSessionLocked(command.ProjectID, command.Name, "")
		if err != nil {
			return err
		}
		createdSession = session.ID
		e.state.Sessions[e.sessionIndex(session.ID)].CreationRequestID = command.RequestID
	case "session.branch", "session.sidechat":
		parentID := command.SessionID
		if parentID == "" {
			parentID = command.ID
		}
		index := e.sessionIndex(parentID)
		if index < 0 {
			return errors.New("parent session not found")
		}
		for _, session := range e.state.Sessions {
			if command.RequestID != "" && session.CreationRequestID == command.RequestID {
				return nil
			}
		}
		parent := e.state.Sessions[index]
		if err := e.ensureSessionDataLocked(parentID); err != nil {
			return err
		}
		sessionID, _, err := e.reserveSessionLocked(e.storage.ActiveRootID())
		if err != nil {
			return err
		}
		side := command.Kind == "session.sidechat"
		session := parent
		session.ID = sessionID
		session.StorageRootID = e.storage.ActiveRootID()
		session.StorageError = ""
		e.loadedSessions[session.ID] = true
		// A side chat stays a child of its parent; a branch is the user's own
		// conversation and takes a place in the conversation list.
		session.ParentSessionID = ""
		session.TeamID, session.TeamMemberID = "", ""
		if side {
			session.ParentSessionID = parentID
		}
		session.SubagentType = ""
		session.ParentRunID = ""
		session.RunningSubagents = 0
		session.Goal = nil
		session.CreationRequestID = command.RequestID
		session.SideChat = side
		session.Title = command.Name
		session.TitlePlaceholder = false
		session.Status = contracts.Idle
		session.Pinned = false
		session.PinOrder = 0
		session.Archived = false
		session.Unread = false
		session.LastOutcome = ""
		session.CreatedAt = time.Now()
		session.UpdatedAt = session.CreatedAt
		if session.Title == "" {
			session.Title = "Branch chat"
			if side {
				session.Title = "Side chat"
			}
		}
		if checkout != nil {
			session.ProjectID = checkout.projectID
			session.CWD, session.Branch, session.WorktreeID = checkout.cwd, checkout.branch, checkout.worktreeID
			session.SourceContext = checkout.source
			checkout.accepted = true
		}
		e.state.Sessions = append([]contracts.Session{session}, e.state.Sessions...)
		e.prompts[session.ID] = model.ClonePrompt(e.prompts[parent.ID])
		if e.contextMemories == nil {
			e.contextMemories = map[string]agent.ContextMemory{}
		}
		if side {
			e.history[session.ID], e.context[session.ID] = e.sideChatSnapshotLocked(parent.ID)
			e.contextMemories[session.ID] = agent.ContextMemoryForView(e.contextMemories[parent.ID], e.context[session.ID])
			e.state.Messages[session.ID] = []contracts.Message{}
		} else {
			e.history[session.ID] = agent.CloneHistoryWithoutTodos(e.history[parent.ID])
			e.context[session.ID] = agent.CloneHistoryWithoutTodos(e.context[parent.ID])
			memory := e.contextMemories[parent.ID]
			memory.Blocks = slices.Clone(memory.Blocks)
			for i := range memory.Blocks {
				memory.Blocks[i].Originals = agent.CloneHistoryWithoutTodos(memory.Blocks[i].Originals)
			}
			e.contextMemories[session.ID] = memory
			messages := contracts.CloneSnapshot(contracts.Snapshot{Messages: map[string][]contracts.Message{parent.ID: e.state.Messages[parent.ID]}}).Messages[parent.ID]
			contracts.RemoveBranchTodos(messages)
			for i := range messages {
				messages[i].ID = id("message")
				messages[i].SessionID = session.ID
				messages[i].Streaming = false
			}
			e.state.Messages[session.ID] = messages
		}
		if session.StorageRootID != parent.StorageRootID {
			if err := e.copyBranchImagesLocked(session.ID, parent.StorageRootID); err != nil {
				return err
			}
		}
		if checkout != nil {
			e.applyGitProjectLocked(session.ProjectID, checkout.repo)
		}
		e.markSessionDirtyLocked(session.ID)
	case "session.update":
		index := e.sessionIndex(command.Session.ID)
		if index < 0 {
			return errors.New("session not found")
		}
		session := &e.state.Sessions[index]
		change := command.Session
		if session.ManagedExecution() && (change.ModelID != nil || change.ReasoningLevel != nil) {
			return errors.New("managed execution settings are read-only")
		}
		if change.Title != nil {
			e.cancelNamingLocked(session.ID)
			session.Title = *change.Title
			session.TitlePlaceholder = false
		}
		if change.Pinned != nil {
			session.Pinned = *change.Pinned
		}
		if change.Archived != nil {
			if *change.Archived && e.executingTeamLocked(session.ID) != nil {
				return errors.New("end the team before archiving its conversation")
			}
			session.Archived = *change.Archived
			if *change.Archived {
				e.state.Queue = slices.DeleteFunc(e.state.Queue, func(q contracts.QueuedMessage) bool { return q.SessionID == session.ID })
				archivedGoal = e.pauseArchivedGoalLocked(session)
			}
		}
		if change.Unread != nil {
			session.Unread = *change.Unread
		}
		if change.PinOrder != nil {
			session.PinOrder = *change.PinOrder
		}
		if change.GroupID != nil {
			if *change.GroupID != "" && e.sessionGroupIndex(*change.GroupID) < 0 {
				return errors.New("session group not found")
			}
			session.GroupID = *change.GroupID
		}
		if change.GroupOrder != nil {
			session.GroupOrder = *change.GroupOrder
		}
		if change.ModelID != nil || change.ReasoningLevel != nil {
			modelID, reasoning := session.ModelID, session.ReasoningLevel
			if err := e.setSessionModelLocked(session, change.ModelID, change.ReasoningLevel); err != nil {
				return err
			}
			if session.ModelID != modelID || session.ReasoningLevel != reasoning {
				e.reconsiderGoalModelLocked(session)
			}
		}
	case "session.acknowledge":
		index := e.sessionIndex(command.SessionID)
		if index < 0 {
			return errors.New("session not found")
		}
		// The failed status marks a result nobody has read yet. Reading it
		// returns the session to idle; LastOutcome keeps naming the failure for
		// the transcript, the menu bar and the failed turn's edit anchor.
		if e.state.Sessions[index].Status == contracts.Errored {
			e.state.Sessions[index].Status = contracts.Idle
		}
	case "session.archive":
		index := e.sessionIndex(command.ID)
		if index < 0 {
			return errors.New("session not found")
		}
		if e.localDesktop && e.state.Sessions[index].Archived && !command.Enabled {
			e.state.Sessions[index].UpdatedAt = time.Now()
		}
		e.state.Sessions[index].Archived = command.Enabled
		if command.Enabled {
			e.state.Queue = slices.DeleteFunc(e.state.Queue, func(q contracts.QueuedMessage) bool { return q.SessionID == command.ID })
			archivedGoal = e.pauseArchivedGoalLocked(&e.state.Sessions[index])
		}
	case "group.create":
		title := strings.TrimSpace(command.Text)
		if title == "" {
			return errors.New("group title is required")
		}
		order := 0
		for _, group := range e.state.SessionGroups {
			order = max(order, group.Order+1)
		}
		e.state.SessionGroups = append(e.state.SessionGroups, contracts.SessionGroup{ID: id("group"), Title: title, Order: order})
	case "group.rename":
		index := e.sessionGroupIndex(command.ID)
		if index < 0 {
			return errors.New("session group not found")
		}
		title := strings.TrimSpace(command.Text)
		if title == "" {
			return errors.New("group title is required")
		}
		e.state.SessionGroups[index].Title = title
	case "group.delete":
		index := e.sessionGroupIndex(command.ID)
		if index < 0 {
			return errors.New("session group not found")
		}
		removed := e.state.SessionGroups[index].ID
		memberIDs := make([]string, 0)
		for _, session := range e.state.Sessions {
			if session.GroupID == removed {
				memberIDs = append(memberIDs, session.ID)
			}
		}
		memberSet := make(map[string]struct{}, len(memberIDs))
		for _, sessionID := range memberIDs {
			memberSet[sessionID] = struct{}{}
			if err := e.ensureSessionDataLocked(sessionID); err != nil {
				return err
			}
		}
		requiredSessions = append(requiredSessions, memberIDs...)
		e.state.SessionGroups = slices.Delete(e.state.SessionGroups, index, index+1)
		for i := range e.state.Sessions {
			if _, ok := memberSet[e.state.Sessions[i].ID]; ok {
				e.state.Sessions[i].GroupID = ""
				e.state.Sessions[i].GroupOrder = 0
				e.markSessionDirtyLocked(e.state.Sessions[i].ID)
			}
		}
	case "session.delete":
		if team := e.executingTeamLocked(command.ID); team != nil {
			return errors.New("end the team before deleting one of its conversations")
		}
		if run := e.runs[command.ID]; run != nil {
			return errors.New("stop the session before deleting it")
		}
		for _, run := range e.runs {
			if run.subagent != nil && run.subagent.parentSessionID == command.ID {
				return errors.New("stop active subagents before deleting their parent session")
			}
		}
		e.cancelNamingLocked(command.ID)
		if index := e.sessionIndex(command.ID); index >= 0 {
			session := e.state.Sessions[index]
			if session.TeamID != "" {
				return errors.New("a team member conversation belongs to its team's history")
			}
			deleted = e.newSessionCleanupLocked(session)
			if session.ManagedExecution() && session.ParentSessionID != "" {
				e.markSessionDirtyLocked(session.ParentSessionID)
			}
		}
		e.state.Sessions = slices.DeleteFunc(e.state.Sessions, func(s contracts.Session) bool { return s.ID == command.ID })
		e.state.TeamRuns = slices.DeleteFunc(e.state.TeamRuns, func(team contracts.TeamRun) bool { return team.SessionID == command.ID })
		delete(e.state.Messages, command.ID)
		e.state.ModelRequests = slices.DeleteFunc(e.state.ModelRequests, func(request contracts.ModelRequest) bool { return request.SessionID == command.ID })
		e.state.Runs = slices.DeleteFunc(e.state.Runs, func(run contracts.Run) bool { return run.SessionID == command.ID })
		e.state.Changes = slices.DeleteFunc(e.state.Changes, func(change contracts.Change) bool { return change.SessionID == command.ID })
		delete(e.history, command.ID)
		delete(e.context, command.ID)
		delete(e.contextMemories, command.ID)
		delete(e.prompts, command.ID)
		delete(e.taskModels, command.ID)
		e.state.Queue = slices.DeleteFunc(e.state.Queue, func(q contracts.QueuedMessage) bool { return q.SessionID == command.ID })
	case "queue.remove", "queue.steer", "queue.send":
		index := e.queuedIndexLocked(command.ID, command.SessionID)
		if index < 0 {
			return errors.New("queued message not found")
		}
		switch command.Kind {
		case "queue.remove":
			e.state.Queue = slices.Delete(e.state.Queue, index, index+1)
		case "queue.steer":
			e.state.Queue[index].Delivery = "steer"
		case "queue.send":
			return e.sendQueuedNowLocked(index)
		}
	case "queue.move":
		return e.moveQueuedLocked(*command.Reorder, command.SessionID)
	case "providers.refresh", "catalog.retry":
		e.refreshProvidersLocked()
		// The remote catalog is what the retry is about: report loading at
		// once and settle when the refresh finishes.
		e.startModelCatalogRefreshLocked()
	case "device.rename":
		for i := range e.state.Devices {
			if e.state.Devices[i].ID == command.ID {
				e.state.Devices[i].Name = command.Name
			}
		}
	default:
		return fmt.Errorf("operation %q is not implemented by the real backend", command.Kind)
	}
	if command.Kind == "settings.update" || (command.Kind == "provider.save" || command.Kind == "provider.delete") &&
		!sameSubagentProfiles(before.Settings.Subagents, e.state.Settings.Subagents) {
		if err := e.state.Settings.AdvanceRevision(); err != nil {
			return err
		}
	}
	if deleted.id != "" {
		if e.pendingSessionCleanup == nil {
			e.pendingSessionCleanup = make(map[string]sessionCleanupRecord)
		}
		e.pendingSessionCleanup[deleted.id] = deleted.sessionCleanupRecord
	}
	if err := e.persistLocked(requiredSessions...); err != nil {
		if deleted.id != "" {
			delete(e.pendingSessionCleanup, deleted.id)
		}
		return err
	}
	if command.Kind == "session.storage.retry" {
		e.retryPendingSessionCleanupLocked()
	}
	if archivedGoal.id != "" {
		delete(e.goalAdmissionRetry, archivedGoal.sessionID)
		e.stopGoalWorkLocked(archivedGoal, e.goalCheckpointLocked(archivedGoal).Tasks)
	}
	if command.Kind == "settings.update" && e.localDesktop && before.Settings.General.AutoArchiveAfter != e.state.Settings.General.AutoArchiveAfter {
		outsideLock = append(outsideLock, func() { e.scanAutoArchive(time.Now()) })
	}
	if command.Kind == "project.create" {
		e.startProjectFilesLocked(e.state.Projects[len(e.state.Projects)-1])
	} else if command.Kind == "project.delete" {
		for _, session := range before.Sessions {
			if command.ID != "" && session.ProjectID == command.ID {
				if err := storage.RemoveSessionLogs(e.storage, session.ID); err != nil {
					log.Printf("remove project %q session %q logs: %v", command.ID, session.ID, err)
				}
			}
		}
		if scan := e.projectScans[command.ID]; scan != nil {
			scan.cancel()
			delete(e.projectScans, command.ID)
		}
	} else if command.Kind == "project.files.refresh" {
		for _, project := range e.state.Projects {
			if project.ID == command.ID {
				e.startProjectFilesLocked(project)
				break
			}
		}
	}
	if command.Kind == "session.delete" {
		delete(e.loadedSessions, command.ID)
		if e.performance.encoding != nil {
			delete(e.performance.encoding.sessions, command.ID)
		}
		e.performance.hookMu.Lock()
		delete(e.performance.hookTranscripts, command.ID)
		e.performance.hookMu.Unlock()
		deleted.owner = e.sessionTools[command.ID]
		delete(e.sessionTools, command.ID)
		if deleted.id != "" || deleted.owner != nil {
			e.enqueueSessionCleanupLocked(deleted)
		}
		delete(e.sessionHookOnce, command.ID)
		delete(e.sessionStarted, command.ID)
		delete(e.goalCheckpoints, command.ID)
		delete(e.goalAdmissionRetry, command.ID)
	}
	if command.Kind == "provider.save" {
		e.cancelProviderNamingLocked(command.Provider.Provider.ID)
		e.invalidateModelChecksLocked(command.Provider.Provider.ID)
		e.invalidateModelFetchesLocked(command.Provider.Provider.ID)
		e.refreshProvidersLocked()
	} else if command.Kind == "provider.delete" {
		e.cancelProviderNamingLocked(command.ID)
		e.invalidateModelChecksLocked(command.ID)
		e.invalidateModelFetchesLocked(command.ID)
		e.refreshProvidersLocked()
	}
	if command.Kind == "settings.update" && before.Settings.General.ThreadNamingModel != e.state.Settings.General.ThreadNamingModel {
		for sessionID := range e.naming {
			e.cancelNamingLocked(sessionID)
		}
	}
	if answerChannel != nil {
		delete(answerOwner.answers, command.ID)
		answerChannel <- contracts.CloneQuestionAnswers(command.QuestionAnswers)
	}
	for _, session := range e.state.Sessions {
		if session.Archived {
			if run := e.runs[session.ID]; run != nil {
				run.cancel()
			}
		}
	}
	if createdSession != "" {
		affectedSession = createdSession
	}
	if fileSubagentsMayChange && !reflect.DeepEqual(fileSubagentsBefore, e.fileSubagentProjectionLocked()) {
		// Settings owns only the model override, but the effective file-agent
		// projection is assembled by the host. Publish that existing full-frame
		// resource event so every subscriber, including observers without a
		// command response, receives both the settings and its derived model.
		e.publishLocked(contracts.Event{Kind: "user.resources.changed"})
	} else {
		e.publishCommandChangedLocked(command.Kind, affectedSession, patchSettingsDeltaLocked(command.Kind, before.Settings, e.state.Settings))
	}
	for _, id := range wokenGoals {
		e.publishLocked(contracts.Event{Kind: "goal.changed", SessionID: id})
	}
	return nil
}

func sameSubagentProfiles(left, right []contracts.SubagentProfile) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if !reflect.DeepEqual(left[index], right[index]) {
			return false
		}
	}
	return true
}

// patchSettingsDeltaLocked 是 settings.update 的站点自证增量：事件前的 Settings 就
// 在命令事务的 before 快照里，所以“哪些字段变了”不用猜——按 contracts 的路径词表
// 逐条比对，只把变了的字段放进一条 `patchSettings` op。
//
// 发不发得出来由编码器现场重放决定（patch.go 的 patchVerifiedEntryOps）：词表之外的
// 字段（sidebarWidth、general.* 等等）一变，重放就不可能等于事件后的设置，帧自动退回
// 整域——4034 B 的整段仍然是对这种变化的唯一表达，不是遗漏。
//
// 不是 settings.update 的命令返回 nil：“没有站点自证”与“这一段没变”是两件事
// （见 patchEntryDelta 的说明）。
func patchSettingsDeltaLocked(kind string, before, after contracts.Settings) patchEntryDelta {
	if kind != "settings.update" {
		return nil
	}
	encodedBefore, err := json.Marshal(before)
	if err != nil {
		return nil
	}
	beforeFields, afterFields := contracts.SettingsFieldValues(before), contracts.SettingsFieldValues(after)
	changed := make(map[string]any, len(afterFields))
	for _, path := range contracts.SettingsFieldPaths() {
		if beforeFields[path] != afterFields[path] {
			changed[path] = afterFields[path]
		}
	}
	var ops []contracts.PatchOp
	if len(changed) > 0 {
		value, err := json.Marshal(changed)
		if err != nil {
			return nil
		}
		ops = []contracts.PatchOp{{
			Domain: contracts.DomainSettings,
			Op:     contracts.PatchOpPatchSettings,
			Value:  value,
		}}
	}
	return patchEntryDelta{contracts.DomainSettings: patchDomainDelta{Before: encodedBefore, Ops: ops}}
}

func removedProviderModelKeys(previous, next model.Provider) []string {
	if previous.ID == "" || previous.ID != next.ID {
		return nil
	}
	current := make(map[string]struct{}, len(next.Models))
	for _, configured := range next.Models {
		current[configured.ID] = struct{}{}
	}
	removed := make([]string, 0)
	for _, configured := range previous.Models {
		if _, ok := current[configured.ID]; !ok {
			removed = append(removed, previous.ID+"/"+configured.ID)
		}
	}
	return removed
}

// resetDeletedSubagentModelsLocked turns a direct Settings model reference
// into an explicit inherit choice after the configured model really disappears.
// Disabled models and providers intentionally do not call this helper: their
// saved selection must return when the configuration becomes available again.
func (e *Engine) resetDeletedSubagentModelsLocked(modelKeys []string) {
	if len(modelKeys) == 0 {
		return
	}
	removed := make(map[string]struct{}, len(modelKeys))
	for _, key := range modelKeys {
		removed[key] = struct{}{}
	}
	for index := range e.state.Settings.Subagents {
		profile := &e.state.Settings.Subagents[index]
		if profile.Model == nil {
			continue
		}
		if _, ok := removed[profile.Model.ModelID]; !ok {
			continue
		}
		profile.Model = nil
		profile.ModelSet = true
		profile.ModelSource = contracts.SubagentModelSourceSettings
	}
}

// publishCommandChangedLocked publishes the one frame a dispatched command sends.
// Each branch names the sections that command wrote, so subscribers get a typed
// delta instead of the whole projection. sessionID is the event session: the
// session the command touched, empty when the command is host-wide or touches
// several rows. delta is the site-certified entry delta of that command (nil for
// every command that has none): the settings branch folds the changed fields into
// one patchSettings op and falls back to the whole section when the change is
// outside the field vocabulary (see patchSettingsDeltaLocked).
//
// The default keeps the catch-all kind on purpose: those commands write sections
// the patch vocabulary cannot express yet, so the only honest frame is the full
// projection. patchSnapshotOnly carries that reason; the list is
//   - project.create/rename/delete/files.refresh and session.project.reorder:
//     Projects has no patch domain (and delete also rewrites Files);
//   - provider.save/reorder/delete and providers.refresh/catalog.retry:
//     customProviders has no patch domain;
//   - file.open/save/create/rename/delete: the file command also rewrites the
//     project row's FilesState;
//   - session.storage.retry: the retry reloads a body, so Sessions, Messages
//     and ContextUsage move together.
func (e *Engine) publishCommandChangedLocked(kind, sessionID string, delta patchEntryDelta) {
	switch kind {
	case "session.create":
		// A new conversation prepends one session row and its empty body. The
		// row is named so the frame can carry that single entry with
		// position:"head" (the host prepends, see newSessionLocked).
		e.publishLocked(contracts.Event{Kind: "session.created", SessionID: sessionID})
	case "session.sidechat", "session.fork":
		// The copy carries the parent's body into the new session.
		e.publishLocked(contracts.Event{Kind: "session.forked"})
	case "session.update", "session.archive", "session.acknowledge":
		// Each of these writes exactly one session row, so the frame can address
		// that entry. Archiving also drops the session's queued rows, which is
		// why the queue is named; "session.updated" is taken by the
		// title/branch path (Sessions only).
		e.publishLocked(contracts.Event{Kind: "session.edited", SessionID: sessionID})
	case "session.reorder":
		// 一条重排改写的是**每一行**的 GroupID/GroupOrder（session_reorder.go），
		// 不是列表顺序：e.state.Sessions 的切片顺序一个下标都不动，所以
		// `reorder` op（一次排列）与它对不上——把两条形状混进同一帧会让客户端
		// 收到“顺序变了”和“顺序没变”两个相反的声明。这里保留整段 Sessions，
		// 实测字节与证伪过程见 patch_ops_test.go 的
		// TestPatchEntryOpsKeepTheRemainingFramesUnderR1 与
		// TestPatchReorderCannotExpressTheSessionReorderBranch。
		e.publishLocked(contracts.Event{Kind: "session.edited"})
	case "session.delete":
		e.publishLocked(contracts.Event{Kind: "session.deleted"})
	case "group.create", "group.rename", "group.delete", "group.reorder":
		// Deleting a group rewrites its members' group fields.
		e.publishLocked(contracts.Event{Kind: "session.groups.changed"})
	case "queue.remove", "queue.move", "queue.steer":
		e.publishLocked(contracts.Event{Kind: "queue.changed"})
	case "settings.update":
		// 字段级增量：只带变了的字段（词表见 contracts.SettingsFieldPaths）；
		// 词表之外的变化由编码器重放失败后自动退回整域。
		e.publishWithEntryOpsLocked(contracts.Event{Kind: "settings.changed"}, delta)
	case "device.rename":
		e.publishLocked(contracts.Event{Kind: "device.changed"})
	default:
		e.publishLocked(contracts.Event{Kind: "state.changed"})
	}
}

// automationOwnsRunLocked reports whether a live automation attempt owns the
// run record. Automation settlement copies the run status into its own record,
// so it must not observe a transient phase that never ends.
func (e *Engine) automationOwnsRunLocked(record contracts.Run) bool {
	if record.RequestID == "" {
		return false
	}
	for _, attempt := range e.state.AutomationRuns {
		if attempt.ID == record.RequestID && attempt.Status == "running" {
			return true
		}
	}
	return false
}

func (e *Engine) newSessionLocked(projectID, title, rootID string) (contracts.Session, error) {
	placeholder := strings.TrimSpace(title) == ""
	if placeholder {
		title = "New conversation"
	}
	if rootID == "" {
		rootID = e.storage.ActiveRootID()
	}
	cwd := ""
	if projectID != "" {
		for _, project := range e.state.Projects {
			if project.ID == projectID {
				cwd = project.Path
				break
			}
		}
		if cwd == "" {
			return contracts.Session{}, errors.New("project not found")
		}
	}
	sessionID, root, err := e.reserveSessionLocked(rootID)
	if err != nil {
		return contracts.Session{}, err
	}
	attached := false
	defer func() {
		if !attached {
			e.releaseEmptySessionDirectories(contracts.Session{ID: sessionID, StorageRootID: rootID, CWD: cwd})
		}
	}()
	if projectID == "" {
		handle, err := os.OpenRoot(root)
		if err != nil {
			return contracts.Session{}, err
		}
		defer handle.Close()
		if err := storage.MkdirRoot(handle, "workspaces", 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return contracts.Session{}, err
		}
		workspace, err := openRealDirectory(handle, "workspaces")
		if err != nil {
			return contracts.Session{}, err
		}
		defer workspace.Close()
		cwd = filepath.Join(root, "workspaces", sessionID)
		if err := storage.MkdirRoot(workspace, sessionID, 0700); err != nil {
			_ = storage.RemoveRoot(handle, filepath.Join("sessions", sessionID))
			return contracts.Session{}, err
		}
	}
	now := time.Now()
	session := contracts.Session{
		ID: sessionID, StorageRootID: rootID, Title: title, TitlePlaceholder: placeholder,
		ProjectID: projectID, CWD: cwd, DeviceID: "local", Status: contracts.Idle, CreatedAt: now, UpdatedAt: now,
	}
	if len(e.state.Models) > 0 {
		session.ModelID = e.state.Models[0].ID
	}
	// 新会话插在列表首位：移动端按快照顺序渲染。条目级 upsert 用
	// position:"head" 表达同一件事（见 patch.go 的 patchEntryOpKinds），
	// 两边顺序因此逐字段相等。
	e.state.Sessions = append([]contracts.Session{session}, e.state.Sessions...)
	e.loadedSessions[session.ID] = true
	e.state.Messages[session.ID] = []contracts.Message{}
	e.history[session.ID], e.context[session.ID] = []model.Message{}, []model.Message{}
	e.markSessionDirtyLocked(session.ID)
	attached = true
	return session, nil
}
