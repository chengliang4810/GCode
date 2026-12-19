package progress

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"gcode/internal/model"
)

const Name = "update_plan"

type Step struct {
	Text   string `json:"step"`
	Status string `json:"status"`
}

type Update struct {
	Explanation string `json:"explanation,omitempty"`
	Plan        []Step `json:"plan"`
}

func Parse(data json.RawMessage) (Update, error) {
	var u Update
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if !json.Valid(data) || decoder.Decode(&u) != nil || u.Plan == nil {
		return Update{}, errors.New("update_plan requires a plan array")
	}
	active := false
	for i, step := range u.Plan {
		u.Plan[i].Text = strings.TrimSpace(step.Text)
		if u.Plan[i].Text == "" {
			return Update{}, errors.New("each step needs text")
		}
		switch step.Status {
		case "completed", "pending":
		case "in_progress":
			if active {
				return Update{}, errors.New("only one step can be in progress")
			}
			active = true
		default:
			return Update{}, fmt.Errorf("invalid step status %q", step.Status)
		}
	}
	return u, nil
}

type Tool struct{}

func (Tool) Concurrent() bool { return false }

func (Tool) Definition() model.Tool {
	step := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"step", "status"},
		"properties": map[string]any{"step": map[string]any{"type": "string", "minLength": 1},
			"status": map[string]any{"type": "string", "enum": []string{"pending", "in_progress", "completed"}}}}
	return model.Tool{Name: Name, Description: "Update the task plan. At most one step may be in progress.", Parameters: map[string]any{
		"type": "object", "properties": map[string]any{"explanation": map[string]any{"type": "string"},
			"plan": map[string]any{"type": "array", "items": step}},
		"required": []string{"plan"}, "additionalProperties": false,
	}}
}

func (Tool) Execute(_ context.Context, _ string, raw json.RawMessage) (model.ToolOutput, error) {
	update, err := Parse(raw)
	if err != nil {
		return model.ToolOutput{}, err
	}
	return model.ToolOutput{Text: "Plan updated", Data: update}, nil
}

const prefix = "Current task plan from successful update_plan:\n"

func IsSnapshot(m model.Message) bool {
	return m.Role == "user" && !m.UserInput && !m.Summary && strings.HasPrefix(m.Text, prefix)
}

func Snapshot(history []model.Message) (model.Message, bool) {
	successful := make(map[string]bool)
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if IsSnapshot(m) {
			return m, true
		}
		if m.Role == "tool" && !m.IsError {
			successful[m.CallID] = true
		}
		if m.Role != "assistant" {
			continue
		}
		for j := len(m.Calls) - 1; j >= 0; j-- {
			call := m.Calls[j]
			if call.Name != Name || !successful[call.ID] {
				continue
			}
			if update, err := Parse([]byte(call.Arguments)); err == nil {
				b, _ := json.Marshal(update)
				return model.Message{Role: "user", Text: prefix + string(b)}, true
			}
		}
		clear(successful)
	}
	return model.Message{}, false
}

func CloneBranch(history []model.Message) []model.Message {
	copied := model.CloneMessages(history)
	kept := copied[:0]
	todoCalls := map[string]bool{}
	for _, message := range copied {
		if IsSnapshot(message) {
			continue
		}
		if message.Role == "assistant" {
			clear(todoCalls)
			message.Calls = slices.DeleteFunc(message.Calls, func(call model.Call) bool {
				if call.Name == Name {
					todoCalls[call.ID] = true
					return true
				}
				return false
			})
			if len(todoCalls) > 0 {
				// Provider replay data can encode the original, unfiltered reply.
				message.Continuation = nil
				if len(message.Calls) == 0 && message.Text == "" && message.Reasoning == "" && len(message.Images) == 0 {
					continue
				}
			}
		}
		if message.Role == "tool" && todoCalls[message.CallID] {
			continue
		}
		kept = append(kept, message)
	}
	clear(copied[len(kept):])
	return kept
}
