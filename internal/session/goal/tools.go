package goal

import (
	"bytes"
	"encoding/json"
	"errors"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func Definitions() []model.Tool {
	tool := func(name, description string, fields map[string]any, required ...string) model.Tool {
		schema := map[string]any{"type": "object", "properties": fields, "additionalProperties": false}
		if len(required) > 0 {
			schema["required"] = required
		}
		return model.Tool{Name: name, Description: description, Parameters: schema}
	}
	return []model.Tool{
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

func (c *Continuation) ApplyTool(previous *contracts.SessionGoal, goalID, name string, raw json.RawMessage, now time.Time) (*contracts.SessionGoal, error) {
	var create struct {
		Objective   string `json:"objective"`
		TokenBudget *int64 `json:"token_budget"`
	}
	var update struct {
		Status contracts.GoalStatus `json:"status"`
	}
	var args any = &struct{}{}
	switch name {
	case "get_goal":
	case "create_goal":
		args = &create
	case "update_goal":
		args = &update
	default:
		return nil, errors.New("unknown goal tool")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if !json.Valid(raw) || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || decoder.Decode(args) != nil {
		return nil, errors.New("invalid " + name + " arguments")
	}
	var next *contracts.SessionGoal
	switch name {
	case "get_goal":
		return previous, nil
	case "create_goal":
		if previous != nil && previous.Status != contracts.GoalComplete {
			return nil, errors.New("an unfinished goal already exists")
		}
		input := contracts.GoalInput{Objective: create.Objective, TokenBudget: create.TokenBudget}
		if err := input.Validate(); err != nil {
			return nil, err
		}
		next = New(contracts.NewID("goal"), input, now)
		next.ActiveSince = &now
	case "update_goal":
		if previous == nil {
			return nil, errors.New("no goal exists")
		}
		if previous.ID != goalID || !c.Current(previous) {
			return nil, errors.New("the goal changed; check get_goal before continuing")
		}
		switch update.Status {
		case contracts.GoalComplete, contracts.GoalPaused, contracts.GoalBlocked:
		default:
			return nil, errors.New("only complete, paused and blocked are allowed")
		}
		if previous.Status == contracts.GoalBudgetLimited && update.Status != contracts.GoalComplete {
			return previous, nil
		}
		if !previous.Running() && previous.Status != contracts.GoalBudgetLimited {
			return nil, errors.New("this goal is not active")
		}
		next = previous.Clone()
		SetStatus(next, update.Status, "", now)
	}
	return next, nil
}
