package engine

import (
	"context"
	"errors"
	"fmt"
	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"gcode/internal/model"
	"gcode/internal/session/queue"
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
	return e.sendWithCheckoutLocked(send, nil, nil)
}

type preparedInput struct {
	prompt  string
	message model.Message
}

func (e *Engine) sendWithCheckoutLocked(send contracts.SendRequest, checkout *gitworkspace.Checkout, prepared *preparedInput) error {
	replacing := send.ReplaceMessageID != ""
	for _, refs := range e.state.RepoRefs {
		if refs.Scope.ProjectID == send.ProjectID && refs.Switching != "" {
			return errors.New("wait for the project's branch switch to finish")
		}
	}
	if !replacing && strings.TrimSpace(contracts.PlainPrompt(send.Text)) == "/compact" {
		return e.compactLocked(send.SessionID, send.RequestID)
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
				checkout.Accepted = true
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
	index := e.state.SessionIndex(sessionID)
	created := index < 0
	var session contracts.Session
	if sessionID != "" && index < 0 {
		return errors.New("session not found")
	}
	if index >= 0 {
		if err := e.journal.EnsureLoaded(sessionID); err != nil {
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
			rootID = checkout.StorageRootID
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
		session.CWD, session.Branch, session.WorktreeID = checkout.CWD, checkout.Branch, checkout.WorktreeID
		session.SourceContext = checkout.Source
		checkout.Repo.Apply(&e.state, session.ProjectID)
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
	case prepared != nil && !session.PlanMode:
		prompt = prepared.prompt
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
		if send.Delivery == "" {
			send.Delivery = contracts.DeliveryFollowUp
		}
		e.state.Queue = append(e.state.Queue, contracts.QueuedMessage{ID: contracts.NewID("queue"), RequestID: send.RequestID, SessionID: sessionID, Text: send.Text, Prompt: prompt, Delivery: send.Delivery, Attachments: slices.Clone(send.Attachments), Annotations: slices.Clone(send.Annotations), DeviceID: send.DeviceID, Branch: send.Branch, WorktreeID: send.WorktreeID, ModelID: session.ModelID, ReasoningLevel: session.ReasoningLevel, CreatedAt: time.Now()})
		if err := e.persistLocked(session.ID); err != nil {
			return err
		}
		e.publishLocked(contracts.Event{Kind: contracts.EventQueueChanged, SessionID: sessionID, RequestID: send.RequestID, RunID: run.id})
		return nil
	}
	var message model.Message
	if prepared != nil && !session.PlanMode {
		message = prepared.message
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
		user.Blocks = append(user.Blocks, contracts.Block{ID: contracts.NewID("block"), Kind: "attachment", Attachment: &attachment})
	}
	for _, item := range send.Annotations {
		annotation := item.Bounded()
		user.Blocks = append(user.Blocks, contracts.Block{ID: contracts.NewID("block"), Kind: "annotation", Annotation: &annotation})
	}
	initialTitle := session.SetInitialTitle(contracts.DisplayPrompt(send.Text))
	if err := e.startLocked(session, send.RequestID); err != nil {
		return err
	}
	if checkout != nil {
		checkout.Accepted = true
	}
	if initialTitle {
		e.startNamingLocked(session, send.Text)
	}
	return nil
}

func (e *Engine) appendTaskInputLocked(session contracts.Session, message model.Message) {
	e.journal.Transcripts[session.ID].Append(message)
}

func (e *Engine) appendUserLocked(sessionID, text string) {
	message := contracts.Message{ID: contracts.NewID("message"), SessionID: sessionID, Role: "user", CreatedAt: time.Now(), Blocks: []contracts.Block{{ID: contracts.NewID("block"), Kind: "text", Text: text}}}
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
	e.journal.Transcripts[session.ID].Interrupt()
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

	if err := e.journal.EnsureLoaded(session.ID); err != nil {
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
	target, err := concreteTarget(providers, session.ModelID, session.ReasoningLevel)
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
	runtime := e.runtimeLocked(session.ID)
	runCtx, execution, err := runtime.Begin(ctx)
	if err != nil {
		return err
	}
	run := &activeRun{
		general:   config.Settings.General,
		Execution: execution, id: contracts.NewID("run"),
		subagent:  child,
		selection: contracts.ModelSelection{ModelID: session.ModelID, Reasoning: session.ReasoningLevel},
		model:     target.model, providers: providers,
	}
	if child != nil {
		run.goal = child.goal
	} else if session.Goal.Running() {
		run.goal = goalScope{session.ID, session.Goal.ID}
		run.goalRevision = session.Goal.Revision
	}
	e.runs[session.ID] = run
	index := e.state.SessionIndex(session.ID)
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
	priorHistory, priorContext := e.journal.Transcripts[session.ID].History, e.journal.Transcripts[session.ID].Context
	priorDirty := maps.Clone(e.journal.Dirty)
	priorRunCount := len(e.state.Runs)
	e.state.Sessions[index].Status = contracts.Working
	e.state.Sessions[index].UpdatedAt = time.Now()
	if run.goal.id != "" && child == nil {
		goal := e.state.Sessions[index].Goal
		now := time.Now()
		goal.ActiveSince, goal.LastSeenAt, goal.UpdatedAt = &now, now, now
	}
	e.state.Runs = append(e.state.Runs, contracts.Run{ID: run.id, SessionID: session.ID, RequestID: requestID, Status: contracts.RunStatusRunning, StartedAt: time.Now()})
	e.journal.Transcripts[session.ID].Interrupt()
	run.sideChat = e.journal.Transcripts[session.ID].SideChatBoundary()
	history := model.CloneMessages(e.journal.Transcripts[session.ID].Context)
	if err := e.persistLocked(session.ID); err != nil {
		delete(e.runs, session.ID)
		e.state.Sessions[index] = priorSession
		e.state.Runs = e.state.Runs[:priorRunCount]
		e.journal.Transcripts[session.ID].History, e.journal.Transcripts[session.ID].Context = priorHistory, priorContext
		e.journal.Dirty = priorDirty
		run.Finish(err)
		return err
	}
	if child == nil {
		if e.taskModels == nil {
			e.taskModels = make(map[string]taskModel)
		}
		e.taskModels[session.ID] = taskModel{selection: run.selection, providers: run.providers}
	}
	e.journal.Logf(session, "run.started run=%q request=%q", run.id, requestID)
	e.publishLocked(contracts.Event{Kind: contracts.EventRunStarted, SessionID: session.ID, RunID: run.id, RequestID: requestID})
	hookSource := "startup"
	for _, previous := range e.state.Runs[:priorRunCount] {
		if previous.SessionID == session.ID {
			hookSource = "resume"
			break
		}
	}
	session.Goal = session.Goal.Clone()
	t := turn{
		live:    sessionModel{core: e, target: target, sessionID: session.ID, run: run, trackReply: true},
		session: session, requestID: requestID, environment: processEnv,
		profiles: contracts.CloneSubagentProfiles(config.Settings.Subagents),
		hooks:    contracts.CloneHookRules(config.Settings.Hooks), once: &runtime.HookOnce,
		skipStart: child != nil || !runtime.FirstTurn(), source: hookSource,
	}
	e.wg.Go(func() {
		defer e.signalSubagentStarted(child)
		t.finish(runCtx, t.execute(runCtx, history))
	})
	return nil
}
