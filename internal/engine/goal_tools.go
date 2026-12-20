package engine

import (
	"context"
	"encoding/json"
	"errors"
	sessions "gcode/internal/session"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	goals "gcode/internal/session/goal"
)

func (e *Engine) goalTools(sessionID string, run *sessions.Execution) []agent.Tool {
	definitions := goals.Definitions()
	result := make([]agent.Tool, 0, len(definitions))
	for _, definition := range definitions {
		result = append(result, sessionTool{definition: definition, execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
			return e.goalTool(ctx, sessionID, run, definition.Name, raw)
		}})
	}
	return result
}

func (e *Engine) goalTool(ctx context.Context, sessionID string, run *sessions.Execution, name string, raw json.RawMessage) (model.ToolOutput, error) {
	var empty model.ToolOutput
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	index := e.state.SessionIndex(sessionID)
	if e.closed || index < 0 || e.runs[sessionID] != run {
		return empty, errors.New("the conversation run has ended")
	}
	session := &e.state.Sessions[index]
	previous := session.Goal
	now := time.Now()
	next, err := run.Continuation.ApplyTool(previous, run.Goal.ID, name, raw, now)
	if err != nil {
		return empty, err
	}
	if next == previous {
		return goals.Result(sessionID, previous, false, now)
	}
	session.Goal = next
	if err := e.persistLocked(sessionID); err != nil {
		session.Goal = previous
		return empty, err
	}
	run.Goal = goals.Scope{SessionID: sessionID, ID: next.ID}
	run.Continuation.Accept(next)
	e.publishLocked(contracts.Event{Kind: contracts.EventGoalChanged, SessionID: sessionID, RunID: run.ID})
	return goals.Result(sessionID, next, true, now)
}
