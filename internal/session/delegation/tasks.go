package delegation

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"strings"
)

//go:embed delegation_prompt.md
var delegationPrompt string

const MaxTasks = 8

type Assignment struct {
	Agent string `json:"agent"`
	Task  string `json:"task"`
}
type Task struct {
	Profile contracts.SubagentProfile
	Prompt  string
}
type Batch struct {
	Tasks      []Task
	Background bool
}

func Definition(profiles []contracts.SubagentProfile) model.Tool {
	names := make([]string, 0, len(profiles))
	for _, profile := range profiles {
		names = append(names, profile.ID)
	}
	agent := map[string]any{"type": "string", "enum": names}
	task := map[string]any{"type": "string", "minLength": 1}
	item := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"agent", "task"}, "properties": map[string]any{"agent": agent, "task": task}}
	return model.Tool{Name: "subagent", Description: "Delegate an isolated task (agent, task) or a parallel batch (tasks). Background results arrive automatically.",
		Parameters: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
			"agent": agent, "task": task,
			"tasks":             map[string]any{"type": "array", "minItems": 1, "maxItems": MaxTasks, "items": item},
			"run_in_background": map[string]any{"type": "boolean"},
		}}}
}

func Instructions(profiles []contracts.SubagentProfile) string {
	var s strings.Builder
	s.WriteString(strings.TrimSpace(delegationPrompt))
	for _, p := range profiles {
		fmt.Fprintf(&s, "\n- %s: %s", p.ID, strings.Join(strings.Fields(p.Description), " "))
	}
	return s.String()
}

func Parse(raw json.RawMessage, profiles []contracts.SubagentProfile) (Batch, error) {
	var input struct {
		Assignment
		Tasks      []Assignment `json:"tasks"`
		Background bool         `json:"run_in_background"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return Batch{}, err
	}
	if input.Tasks == nil {
		input.Tasks = []Assignment{input.Assignment}
	} else if input.Agent != "" || input.Task != "" || len(input.Tasks) == 0 || len(input.Tasks) > MaxTasks {
		return Batch{}, fmt.Errorf("provide either agent and task, or 1..%d tasks", MaxTasks)
	}
	batch := Batch{Background: input.Background}
	for _, item := range input.Tasks {
		item.Task = strings.TrimSpace(item.Task)
		if item.Task == "" || item.Agent == "" {
			return Batch{}, errors.New("each task requires agent and task")
		}
		var agent contracts.SubagentProfile
		for _, p := range profiles {
			if p.ID == item.Agent && !p.Disabled {
				agent = p
				break
			}
		}
		if agent.ID == "" {
			return Batch{}, fmt.Errorf("unknown subagent %q", item.Agent)
		}
		batch.Tasks = append(batch.Tasks, Task{Profile: agent, Prompt: item.Task})
	}
	return batch, nil
}

func (t Task) Selection(parent contracts.ModelSelection) contracts.ModelSelection {
	selected := t.Profile.Model
	if selected == nil {
		return parent
	}
	if selected.ModelID != "" && selected.ModelID != contracts.SubagentInheritModel {
		return *selected
	}
	if selected.Reasoning != "" {
		parent.Reasoning = selected.Reasoning
	}
	return parent
}
