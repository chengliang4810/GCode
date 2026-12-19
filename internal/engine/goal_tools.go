package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	goals "gcode/internal/session/goal"
	"time"
)

func (e *Engine) goalTools(sessionID string, run *activeRun) []agent.Tool {
	tool := func(name, description string, fields map[string]any, required ...string) agent.Tool {
		schema := map[string]any{"type": "object", "properties": fields, "additionalProperties": false}
		if len(required) > 0 {
			schema["required"] = required
		}
		return delegationTool{
			definition: model.Tool{Name: name, Description: description, Parameters: schema},
			execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
				return e.goalTool(ctx, sessionID, run, name, raw)
			},
		}
	}
	return []agent.Tool{
		tool("get_goal", "Read the current thread goal, status and remaining budget.", map[string]any{}),
		tool("create_goal", "Create a goal only when the user explicitly requests one and no unfinished goal exists.", map[string]any{
			"objective":    map[string]any{"type": "string"},
			"token_budget": map[string]any{"type": "integer", "minimum": 1},
		}, "objective"),
		tool("update_goal", "Mark verified work complete, report a persistent blocker, or pause at the user's explicit request.", map[string]any{
			"status": map[string]any{"type": "string", "enum": []string{"complete", "blocked", "paused"}},
		}, "status"),
	}
}

func (e *Engine) goalTool(ctx context.Context, sessionID string, run *activeRun, name string, raw json.RawMessage) (model.ToolOutput, error) {
	var empty model.ToolOutput
	var create struct {
		Objective   string `json:"objective"`
		TokenBudget *int64 `json:"token_budget"`
	}
	var update struct {
		Status contracts.GoalStatus `json:"status"`
	}
	var args any = &struct{}{}
	switch name {
	case "create_goal":
		args = &create
	case "update_goal":
		args = &update
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if !json.Valid(raw) || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || decoder.Decode(args) != nil {
		return empty, errors.New("invalid " + name + " arguments")
	}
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
	var next *contracts.SessionGoal
	switch name {
	case "get_goal":
		return goals.Result(sessionID, previous, false, now)
	case "create_goal":
		if previous != nil && previous.Status != contracts.GoalComplete {
			return empty, errors.New("an unfinished goal already exists")
		}
		input := contracts.GoalInput{Objective: create.Objective, TokenBudget: create.TokenBudget}
		if err := input.Validate(); err != nil {
			return empty, err
		}
		next = goals.New(contracts.NewID("goal"), input, now)
		next.ActiveSince = &now
	case "update_goal":
		if previous == nil {
			return empty, errors.New("no goal exists")
		}
		if previous.ID != run.goal.id || (previous.Revision != run.goalRevision && previous.Status != contracts.GoalBudgetLimited) {
			return empty, errors.New("the goal changed; check get_goal before continuing")
		}
		switch update.Status {
		case contracts.GoalComplete, contracts.GoalPaused, contracts.GoalBlocked:
		default:
			return empty, errors.New("only complete, paused and blocked are allowed")
		}
		if previous.Status == contracts.GoalBudgetLimited && update.Status != contracts.GoalComplete {
			return goals.Result(sessionID, previous, false, now)
		}
		if !previous.Running() && previous.Status != contracts.GoalBudgetLimited {
			return empty, errors.New("this goal is not active")
		}
		next = previous.Clone()
		goals.SetStatus(next, update.Status, "", now)
	}
	session.Goal = next
	if err := e.persistLocked(sessionID); err != nil {
		session.Goal = previous
		return empty, err
	}
	run.goal, run.goalRevision = goalScope{sessionID, next.ID}, next.Revision
	e.publishLocked(contracts.Event{Kind: contracts.EventGoalChanged, SessionID: sessionID, RunID: run.id})
	return goals.Result(sessionID, next, name == "update_goal", now)
}
