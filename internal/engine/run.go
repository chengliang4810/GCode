package engine

import (
	"context"
	"errors"
	"fmt"
	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"gcode/internal/model"
	"gcode/internal/session/delegation"
	goals "gcode/internal/session/goal"
	"gcode/internal/session/queue"
	"gcode/internal/workspace"
	"maps"
	"os"
	"strings"
	"time"
)

// messagePersistInterval bounds how often a running turn rewrites its
// conversation. A host ticker flushes skipped records even while a tool is
// waiting. This is a scheduling interval, not a hard bound on disk latency.
const messagePersistInterval = 5 * time.Second

func (e *Engine) sendLocked(send contracts.SendMessage) error {
	return e.sendWithCheckoutLocked(send, nil, nil)
}

type preparedInput struct {
	prompt  string
	message model.Message
}

func (e *Engine) sendWithCheckoutLocked(send contracts.SendMessage, checkout *gitworkspace.Checkout, prepared *preparedInput) error {
	replacing := send.ReplaceMessageID != ""
	if err := gitworkspace.CheckBranch(e.state.RepoRefs, send.ProjectID); err != nil {
		return err
	}
	if !replacing && strings.TrimSpace(contracts.PlainPrompt(send.Text)) == "/compact" {
		return e.compactLocked(send.SessionID, send.RequestID)
	}
	if e.library.Submitted(send.RequestID) {
		return nil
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
	files, err := workspace.ResolveAttachments(send.Attachments, e.state.Attachments)
	if err != nil {
		return err
	}
	send.Attachments = files
	sessionID := send.SessionID
	index := e.state.SessionIndex(sessionID)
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
		session, err = e.journal.Create(contracts.CreateSession{ProjectID: send.ProjectID}, rootID)
		if err != nil {
			return err
		}
		sessionID = session.ID
		index = 0
		if checkout != nil {
			session = checkout.Attach(&e.state, index)
		}
		session.PlanMode = send.PlanMode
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
		if session.Archived {
			return errors.New("wait for the archived conversation to stop before sending")
		}
		if run.Compacting {
			return errors.New("wait for context compaction to finish before sending")
		}
		if len(files) > 0 {
			if err := e.withStateUnlocked(false, func() error { return e.uploads().Check(files) }); err != nil {
				return err
			}
		}
		e.state.Queue, err = queue.Append(e.state.Queue, session, send, prompt)
		if err != nil {
			return err
		}
		if err := e.persistLocked(session.ID); err != nil {
			return err
		}
		e.publishLocked(contracts.Event{Kind: contracts.EventQueueChanged, SessionID: sessionID, RequestID: send.RequestID, RunID: run.ID})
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
	send.SessionID = sessionID
	e.journal.RecordInput(send, message)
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

func (e *Engine) resumeTurnLocked(session contracts.Session, requestID string) error {
	e.journal.Transcripts[session.ID].Interrupt()
	e.journal.Transcripts[session.ID].Append(model.Message{Role: "user", Text: "Continue from the saved state. Inspect any uncertain effects before retrying. Do not repeat completed actions."})
	return e.startLocked(session, requestID)
}

func (e *Engine) startLocked(session contracts.Session, requestID string) error {
	return e.startRunLocked(context.Background(), session, requestID, nil)
}

func (e *Engine) startRunLocked(
	ctx context.Context,
	session contracts.Session,
	requestID string,
	child *delegation.Child,
) error {
	return e.startRunWithModelLocked(ctx, session, requestID, child, nil)
}

func (e *Engine) startRunWithModelLocked(
	ctx context.Context,
	session contracts.Session,
	requestID string,
	child *delegation.Child,
	accepted *taskModel,
) error {

	if err := e.journal.EnsureLoaded(session.ID); err != nil {
		return err
	}
	if err := gitworkspace.CheckBranch(e.state.RepoRefs, session.ProjectID); err != nil {
		return err
	}
	config, err := e.sessionProfileLocked(session)
	if err != nil {
		return err
	}
	providers := config.Providers
	if accepted != nil {
		providers = accepted.providers
	}
	if child != nil {
		providers = child.Providers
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
	runtime := e.runtimeLocked(session.ID)
	runCtx, run, err := runtime.Begin(ctx)
	if err != nil {
		return err
	}
	run.General, run.Subagent = config.Settings.General, child
	run.Selection = contracts.ModelSelection{ModelID: session.ModelID, Reasoning: session.ReasoningLevel}
	run.Model, run.Providers = target.model, providers
	if child != nil {
		run.Goal = child.Goal
	} else if session.Goal.Running() {
		run.Goal = goals.Scope{SessionID: session.ID, ID: session.Goal.ID}
		run.Continuation.Accept(session.Goal)
	}
	e.runs[session.ID] = run
	index := e.state.SessionIndex(session.ID)
	priorSession := e.state.Sessions[index]
	priorSession.Goal = priorSession.Goal.Clone()
	if child == nil && accepted == nil && priorSession.Archived {
		session.SetArchived(false, time.Now())
		e.state.Sessions[index].SetArchived(false, session.UpdatedAt)
	}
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
	if run.Goal.ID != "" && child == nil {
		goal := e.state.Sessions[index].Goal
		now := time.Now()
		goal.ActiveSince, goal.LastSeenAt, goal.UpdatedAt = &now, now, now
	}
	e.state.Runs = append(e.state.Runs, contracts.Run{ID: run.ID, SessionID: session.ID, RequestID: requestID, Status: contracts.RunStatusRunning, StartedAt: time.Now()})
	e.journal.Transcripts[session.ID].Interrupt()
	run.SideChat = e.journal.Transcripts[session.ID].SideChatBoundary()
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
		e.taskModels[session.ID] = taskModel{selection: run.Selection, providers: run.Providers}
	}
	e.journal.Logf(session, "run.started run=%q request=%q", run.ID, requestID)
	e.publishLocked(contracts.Event{Kind: contracts.EventRunStarted, SessionID: session.ID, RunID: run.ID, RequestID: requestID})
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
		session: session, requestID: requestID,
		profiles: contracts.CloneSubagentProfiles(config.Settings.Subagents),
		hooks:    contracts.CloneHookRules(config.Settings.Hooks), once: &runtime.HookOnce,
		skipStart: child != nil || !runtime.FirstTurn(), source: hookSource,
	}
	e.wg.Go(func() {
		defer child.SignalStarted()
		t.finish(runCtx, t.execute(runCtx, history))
	})
	return nil
}
