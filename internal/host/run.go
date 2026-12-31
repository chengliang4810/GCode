package host

import (
	"context"
	"errors"
	"fmt"
	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"gcode/internal/model"
	sessions "gcode/internal/session"
	"gcode/internal/session/delegation"
	"gcode/internal/session/queue"
	"gcode/internal/workspace"
	"os"
	"slices"
	"strings"
	"time"
)

// messagePersistInterval bounds how often a running turn rewrites its
// conversation. A host ticker flushes skipped records even while a tool is
// waiting. This is a scheduling interval, not a hard bound on disk latency.
const messagePersistInterval = 5 * time.Second

func (e *Host) sendLocked(send contracts.SendMessage) error {
	return e.sendWithCheckoutLocked(send, nil, nil)
}

type preparedInput struct {
	prompt  string
	message model.Message
}

func (e *Host) checkDeliveryLocked(send contracts.SendMessage) error {
	switch send.Delivery {
	case contracts.DeliverySteer:
		return e.runs[send.SessionID].CheckSteering(send.RunID)
	case contracts.DeliveryFollowUp:
		return e.runs[send.SessionID].CheckTarget(send.RunID)
	}
	return nil
}

func (e *Host) sendWithCheckoutLocked(send contracts.SendMessage, checkout *gitworkspace.Checkout, prepared *preparedInput) error {
	replacing := send.ReplaceMessageID != ""
	if err := gitworkspace.CheckBranch(e.state.RepoRefs, send.ProjectID); err != nil {
		return err
	}
	if e.library.Submitted(send.RequestID) {
		return nil
	}
	if send.SessionID != "" && send.RequestID != "" {
		for _, message := range e.state.Messages[send.SessionID] {
			if message.RequestID == send.RequestID {
				return nil
			}
		}
	}
	if err := e.checkDeliveryLocked(send); err != nil {
		return err
	}
	if !replacing && strings.TrimSpace(contracts.PlainPrompt(send.Text)) == "/compact" {
		return e.compactLocked(send.SessionID, send.RequestID)
	}
	if !replacing {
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
	var prompt string
	if prepared != nil {
		prompt = prepared.prompt
	} else {
		promptCWD, err := e.sessionPromptDirectoryLocked(session, send.Text)
		if err != nil {
			return err
		}
		prompt, err = e.expandPromptLocked(promptCWD, send.Text)
		if err != nil {
			return err
		}
	}
	e.state.Sessions[index] = session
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
		if err := e.checkDeliveryLocked(send); err != nil {
			return err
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
	if prepared != nil {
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

func (e *Host) resumeTurnLocked(session contracts.Session, requestID string) error {
	e.journal.Transcripts[session.ID].Interrupt()
	e.journal.Transcripts[session.ID].Append(model.Message{Role: "user", Text: "Continue from the saved state. Inspect any uncertain effects before retrying. Do not repeat completed actions."})
	return e.startLocked(session, requestID)
}

func (e *Host) startLocked(session contracts.Session, requestID string) error {
	return e.startRunLocked(e.background, session, requestID, nil)
}

func (e *Host) startRunLocked(
	ctx context.Context,
	session contracts.Session,
	requestID string,
	child *delegation.Child,
) error {
	return e.startRunWithModelLocked(ctx, session, requestID, child, nil)
}

func (e *Host) startRunWithModelLocked(
	ctx context.Context,
	session contracts.Session,
	requestID string,
	child *delegation.Child,
	accepted *sessions.AcceptedModel,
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
		providers = accepted.Providers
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
	if err := e.acceptExecutionLocked(&session, run, requestID, child == nil && accepted == nil); err != nil {
		return err
	}
	e.noteProjectWorkLocked(session.ID, "", nil)
	history := model.CloneMessages(e.journal.Transcripts[session.ID].Context)
	skipStart := child != nil || !runtime.FirstTurn()
	hookSource := "startup"
	if !skipStart && slices.ContainsFunc(e.state.Runs, func(r contracts.Run) bool { return r.SessionID == session.ID && r.ID != run.ID }) {
		hookSource = "resume"
	}
	session.Goal = session.Goal.Clone()
	t := turn{
		live:    sessionModel{core: e, target: target, sessionID: session.ID, run: run, trackReply: true},
		session: session, requestID: requestID,
		profiles: contracts.CloneSubagentProfiles(config.Settings.Subagents),
		hooks:    contracts.CloneHookRules(config.Settings.Hooks), once: &runtime.HookOnce,
		skipStart: skipStart, source: hookSource,
	}
	t.assignedAgent, t.readOnly, t.boardTask = e.workRoleLocked(session.ID)
	t.browser = e.browserRouteLocked(session.ID, t.boardTask || t.assignedAgent != "" || session.ManagedExecution() || e.automatedBrowserLocked(session.ID))
	e.wg.Go(func() {
		defer child.SignalStarted()
		t.finish(runCtx, t.execute(runCtx, history))
	})
	return nil
}

func (e *Host) acceptExecutionLocked(input *contracts.Session, run *sessions.Execution, requestID string, restore bool) error {
	if err := e.withStateUnlocked(false, func() error {
		probe, cancel := context.WithTimeout(e.background, gitworkspace.SourceTimeout)
		defer cancel()
		if err := e.git.CheckRun(probe, input.CWD); err != nil {
			return err
		}
		return gitworkspace.SessionBinding(*input).Verify(probe, input.CWD)
	}); err != nil {
		run.Finish(err)
		return err
	}
	rollback := e.journal.StageExecution(input, run, requestID, restore, time.Now())
	e.runs[input.ID] = run
	if err := e.persistLocked(input.ID); err != nil {
		delete(e.runs, input.ID)
		rollback()
		run.Finish(err)
		return err
	}
	e.pendingSaveLocked(input.ID, false)
	run.AcceptModel()
	e.journal.Logf(*input, "run.started run=%q request=%q", run.ID, requestID)
	e.publishLocked(contracts.Event{Kind: contracts.EventRunStarted, SessionID: input.ID, RunID: run.ID, RequestID: requestID})
	return nil
}
