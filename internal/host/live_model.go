package host

import (
	"cmp"
	"context"
	"errors"
	registry "gcode/internal/providers"
	sessions "gcode/internal/session"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/compaction"
)

// Automatic results resume the task's accepted model, even if the picker now
// displays a different selection for the next user input.
func (e *Host) startAutomaticLocked(session contracts.Session, requestID string) error {
	accepted := e.runtimes[session.ID].LastModel()
	if accepted == nil {
		return e.startLocked(session, requestID)
	}
	session.ModelID, session.ReasoningLevel = accepted.Selection.ModelID, accepted.Selection.Reasoning
	return e.startRunWithModelLocked(e.background, session, requestID, nil, accepted)
}

// setSessionModelLocked validates the next selection without changing an
// already admitted request. An explicit invalid effort remains an error.
func (e *Host) setSessionModelLocked(session *contracts.Session, modelID, reasoning *string) error {
	if modelID != nil && *modelID != session.ModelID {
		session.ModelID = *modelID
		session.ReasoningLevel = ""
	}
	if reasoning != nil {
		session.ReasoningLevel = *reasoning
	}
	providers := e.providers
	if session.CWD != "" {
		cfg, err := e.sessionProfileLocked(*session)
		if err != nil {
			return err
		}
		providers = cfg.Providers
	}
	_, selected, err := registry.Resolve(providers, session.ModelID)
	if err != nil {
		return err
	}
	effort, err := selected.ResolveEffort(session.ReasoningLevel)
	if err != nil {
		return err
	}
	session.ReasoningLevel = model.ReasoningLabel(effort)
	return nil
}

// sessionModel uses the configuration accepted with the user input. A later
// picker/settings edit changes the next task, never this task's tool rounds,
// retries, hooks or completion checks.
type sessionModel struct {
	core       *Host
	target     modelTarget
	sessionID  string
	run        *sessions.Execution
	trackReply bool
}

func (m sessionModel) contextLimits() compaction.Limits {
	t := m.target
	return compaction.Limits{Window: t.model.ContextWindow, MaxOutput: t.model.RequestOutputLimit(t.provider.Protocol), ModelKey: model.ContextKey(t.provider, t.model, t.effort)}
}

func (m sessionModel) Stream(ctx context.Context, request model.Request, emit func(model.Delta) error) (model.Result, error) {
	if err := ctx.Err(); err != nil {
		return model.Result{}, err
	}
	t := m.target
	e := m.core
	e.mu.Lock()
	var session contracts.Session
	if m.sessionID != "" {
		index := e.state.SessionIndex(m.sessionID)
		if index < 0 {
			e.mu.Unlock()
			return model.Result{}, errors.New("session not found")
		}
		session = e.state.Sessions[index]
	}
	session.ModelID, session.ReasoningLevel = t.key(), model.ReasoningLabel(t.effort)
	provider, selected, effort := t.provider, t.model, t.effort
	gateway, err := e.bindModelLocked(provider, selected)
	if err != nil {
		e.mu.Unlock()
		return model.Result{}, err
	}
	if m.run != nil {
		gateway.RetryBudget = &m.run.RetryBudget
		if m.run.AutomationID != "" {
			gateway.StreamIdleTimeout = model.RequestTimeout
		}
	}
	tracking := m.trackReply && emit != nil
	var replyID string
	sharedPrefix := tracking || (request.ContextChange == "summary" && !request.BoundedSummary)
	if sharedPrefix {
		request.CacheRoot = cmp.Or(e.journal.Transcripts[session.ID].Prompt.CacheRoot, session.ID)
	}
	if tracking {
		replyID = m.run.Reply.ID
		messages := e.state.Messages[session.ID]
		if reply := m.run.Reply.Current(messages); reply != nil && reply.ModelID != session.ModelID {
			reply.ModelID = session.ModelID
			e.publishLocked(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: session.ID, RunID: m.run.ID, Message: reply})
		}
	}
	e.mu.Unlock()
	request.Effort = effort
	if gateway.Recorder != nil {
		gateway.DiagnosticSecrets = append(gateway.DiagnosticSecrets, e.mcpSessions.RedactionValues(m.sessionID)...)
		if m.run != nil {
			for _, configured := range m.run.Providers {
				gateway.DiagnosticSecrets = append(gateway.DiagnosticSecrets, configured.APIKey)
			}
		}
	}
	if tracking {
		e.mu.Lock()
		e.journal.Transcripts[session.ID].Prompt = sessions.StoredPrompt(request)
		persistErr := e.saveRunLocked(session.ID, m.run)
		e.mu.Unlock()
		if persistErr != nil {
			return model.Result{}, persistErr
		}
	}
	wire := request
	if sharedPrefix && slices.ContainsFunc(request.Tools, func(d model.Tool) bool { return d.Name == "skill" }) {
		wire.History = skillMessages(request.History)
	}
	result, err := m.streamAttempts(ctx, gateway, wire, emit)
	if err == nil && tracking {
		result.Message.ReplyID = replyID
		compaction.RecordUsage(request, &result, model.ContextKey(provider, selected, effort))
	}
	return result, err
}
