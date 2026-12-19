package engine

import (
	"context"
	"errors"
	"fmt"
	registry "gcode/internal/providers"
	sessions "gcode/internal/session"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/compaction"
	goals "gcode/internal/session/goal"
)

type taskModel struct {
	selection contracts.ModelSelection
	providers []model.Provider
}

// Automatic results resume the task's accepted model, even if the picker now
// displays a different selection for the next user input.
func (e *Engine) startAutomaticLocked(session contracts.Session, requestID string) error {
	accepted, ok := e.taskModels[session.ID]
	if !ok {
		return e.startLocked(session, requestID)
	}
	session.ModelID, session.ReasoningLevel = accepted.selection.ModelID, accepted.selection.Reasoning
	return e.startRunWithModelLocked(context.Background(), session, requestID, nil, &accepted)
}

// setSessionModelLocked validates the next selection without changing an
// already admitted request. An explicit invalid effort remains an error.
func (e *Engine) setSessionModelLocked(session *contracts.Session, modelID, reasoning *string) error {
	if modelID != nil && *modelID != session.ModelID {
		session.ModelID = *modelID
		session.ReasoningLevel = ""
	}
	if reasoning != nil {
		session.ReasoningLevel = *reasoning
	}
	providers := e.providers
	if session.CWD != "" {
		cfg, err := e.projectProfileLocked(session.CWD)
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
	core       *Engine
	target     modelTarget
	sessionID  string
	run        *activeRun
	trackReply bool
}

func (m sessionModel) contextLimits() compaction.Limits {
	t := m.target
	return compaction.Limits{Window: t.model.ContextWindow, MaxOutput: t.model.RequestOutputLimit(t.provider.Protocol, false), ModelKey: model.ContextKey(t.provider, t.model, t.effort)}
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
	if m.trackReply && emit != nil {
		if m.run.subagent == nil {
			if g := e.goalLocked(m.run.goal); g != nil {
				m.run.goalRevision = g.Revision
				m.run.goalBudgetSeen = g.Status == contracts.GoalBudgetLimited
				if text := goals.Instructions(g); text != "" {
					request.System += "\n\n" + text
				}
			}
		}
		messages := e.state.Messages[session.ID]
		if reply := m.run.reply.Current(messages); reply != nil && reply.ModelID != session.ModelID {
			reply.ModelID = session.ModelID
			e.publishLocked(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: session.ID, RunID: m.run.id, Message: reply})
		}
	}
	e.mu.Unlock()
	request.Effort = effort
	// Keep all connected tools in the loop. Each protocol receives only the
	// definitions it can encode, including after a cross-protocol switch.
	tools := make([]model.Tool, 0, len(request.Tools))
	for _, tool := range request.Tools {
		if warning := sessions.MCPWarning(tool.Name, provider.Protocol); warning != "" {
			if tool.Name == request.RequiredTool {
				return model.Result{}, fmt.Errorf("%s cannot encode the required tool %s", provider.Protocol, tool.Name)
			}
			request.System += "\n" + warning
			continue
		}
		tools = append(tools, tool)
	}
	request.Tools = tools
	if m.trackReply && emit != nil {
		e.mu.Lock()
		e.journal.Transcripts[session.ID].Prompt = model.ClonePrompt(model.Prompt{System: request.System, Tools: request.Tools, Effort: request.Effort})
		persistErr := e.persistLocked(session.ID)
		e.mu.Unlock()
		if persistErr != nil {
			return model.Result{}, persistErr
		}
	}
	bound := meteredModel{inner: gateway, core: e, sessionID: session.ID, turnID: m.run.id, provider: provider, modelID: selected.ID}
	result, err := bound.Stream(ctx, request, emit)
	if err == nil && m.trackReply && emit != nil {
		compaction.RecordUsage(request, &result, model.ContextKey(provider, selected, effort))
	}
	return result, err
}
