package engine

import (
	"context"
	"errors"
	"fmt"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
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
	_, selected, err := resolveConfiguredModel(providers, session.ModelID)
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
	sessionID  string
	run        *activeRun
	trackReply bool
}

func (m sessionModel) selectionLocked() (contracts.Session, model.Provider, model.Model, error) {
	e := m.core
	index := e.sessionIndex(m.sessionID)
	if index < 0 {
		return contracts.Session{}, model.Provider{}, model.Model{}, errors.New("session not found")
	}
	session := e.state.Sessions[index]
	session.ModelID, session.ReasoningLevel = m.run.selection.ModelID, m.run.selection.Reasoning
	provider, selected, err := resolveConfiguredModel(m.run.providers, session.ModelID)
	return session, provider, selected, err
}

func (m sessionModel) contextLimits() agent.ContextLimits {
	m.core.mu.Lock()
	defer m.core.mu.Unlock()
	session, provider, selected, _ := m.selectionLocked()
	// Invalid configuration is reported at the request boundary.
	effort, _ := selected.ResolveEffort(session.ReasoningLevel)
	limits := agent.ContextLimits{Window: selected.ContextWindow, MaxOutput: selected.RequestOutputLimit(provider.Protocol, false), ModelKey: model.ContextKey(provider, selected, effort)}
	return limits
}

func (m sessionModel) Stream(ctx context.Context, request model.Request, emit func(model.Delta) error) (model.Result, error) {
	if err := ctx.Err(); err != nil {
		return model.Result{}, err
	}
	target, err := concreteTarget(m.run.providers, m.run.selection.ModelID, m.run.selection.Reasoning)
	if err != nil {
		return model.Result{}, err
	}
	return m.streamTarget(ctx, request, emit, target)
}

func (m sessionModel) streamTarget(ctx context.Context, request model.Request, emit func(model.Delta) error, t modelTarget) (model.Result, error) {
	e := m.core
	e.mu.Lock()
	var session contracts.Session
	if m.sessionID != "" {
		index := e.sessionIndex(m.sessionID)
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
		if index := m.run.messageIndex; index < len(messages) && messages[index].ID == m.run.messageID && messages[index].ModelID != session.ModelID {
			messages[index].ModelID = session.ModelID
			e.publishLocked(contracts.Event{Kind: "message.changed", SessionID: session.ID, RunID: m.run.id, Message: &messages[index]})
		}
	}
	e.mu.Unlock()
	request.Effort = effort
	// Keep all connected tools in the loop. Each protocol receives only the
	// definitions it can encode, including after a cross-protocol switch.
	tools := make([]model.Tool, 0, len(request.Tools))
	for _, tool := range request.Tools {
		if warning := mcpToolProtocolWarning(tool.Name, provider.Protocol); warning != "" {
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
		e.prompts[session.ID] = model.ClonePrompt(model.Prompt{System: request.System, Tools: request.Tools, Effort: request.Effort})
		persistErr := e.persistLocked(session.ID)
		e.mu.Unlock()
		if persistErr != nil {
			return model.Result{}, persistErr
		}
	}
	bound := meteredModel{inner: gateway, core: e, sessionID: session.ID, turnID: m.run.id, provider: provider, modelID: selected.ID}
	result, err := bound.Stream(ctx, request, emit)
	result.ContextModelKey = model.ContextKey(provider, selected, effort)
	return result, err
}
