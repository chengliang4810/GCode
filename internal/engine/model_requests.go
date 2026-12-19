package engine

import (
	"context"
	"gcode/internal/contracts"
	"gcode/internal/model"
	goals "gcode/internal/session/goal"
	"time"
)

func (m sessionModel) streamAttempts(ctx context.Context, gateway *model.Gateway, request model.Request, emit func(model.Delta) error) (model.Result, error) {
	retrying := false
	defer func() {
		if retrying {
			m.updateRetry(nil)
		}
	}()
	project := func(delta model.Delta) error {
		if delta.Retry != nil {
			m.updateRetry(delta.Retry)
			retrying = true
		} else if retrying && (delta.Text != "" || delta.Reasoning != "" || delta.Output) {
			m.updateRetry(nil)
			retrying = false
		}
		if emit != nil {
			return emit(delta)
		}
		return nil
	}
	return gateway.StreamWithAttempts(ctx, request, project, m.recordAttempt)
}

func (m sessionModel) recordAttempt(result model.Result) error {
	m.core.mu.Lock()
	defer m.core.mu.Unlock()
	if m.core.state.SessionIndex(m.sessionID) < 0 {
		return nil
	}
	m.core.state.ModelRequests = append(m.core.state.ModelRequests, contracts.ModelRequest{
		SessionID: m.sessionID, TurnID: m.run.id,
		ProviderID: m.target.provider.ID, ProviderName: m.target.provider.Name, ModelID: m.target.model.ID,
		Usage: result.Usage, DecodeDuration: result.DecodeDuration,
		RequestDuration:   result.RequestDuration,
		FirstTokenLatency: result.FirstTokenLatency, FirstTokenObserved: result.FirstTokenObserved,
	})
	// Accounting survives an error or cancellation even when no assistant
	// execution message can safely be committed.
	if run := m.core.runs[m.sessionID]; run != nil && run.id == m.run.id {
		if g := m.core.goalLocked(run.goal); g.Running() {
			goals.Account(g, result.Usage, time.Now())
			if run.goal.sessionID != m.sessionID {
				if err := m.core.persistProgressLocked(run.goal.sessionID); err != nil {
					return err
				}
			}
			m.core.publishLocked(contracts.Event{Kind: contracts.EventGoalChanged, SessionID: run.goal.sessionID})
		}
	}
	err := m.core.persistProgressLocked(m.sessionID)
	m.core.publishLocked(contracts.Event{Kind: contracts.EventModelRequestRecorded, SessionID: m.sessionID, RunID: m.run.id})
	return err
}

func (m sessionModel) updateRetry(status *model.RetryStatus) {
	// Naming has no active turn and must not replace the main run's status.
	if m.run.id == "" {
		return
	}
	m.core.mu.Lock()
	defer m.core.mu.Unlock()
	run := m.core.runs[m.sessionID]
	index := m.core.state.SessionIndex(m.sessionID)
	if m.core.closed || run == nil || run.id != m.run.id || index < 0 {
		return
	}
	session := &m.core.state.Sessions[index]
	if status == nil && session.ModelRetry == nil {
		return
	}
	session.ModelRetry = nil
	if status != nil {
		copy := *status
		session.ModelRetry = &copy
	}
	m.core.publishLocked(contracts.Event{Kind: contracts.EventModelRetryUpdated, SessionID: m.sessionID, RunID: m.run.id})
}
