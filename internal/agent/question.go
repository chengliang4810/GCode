package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

type QuestionTool struct {
	Ask func(context.Context, []contracts.QuestionPage) ([]contracts.QuestionAnswer, error)
}

var errQuestionUnavailable = errors.New("request_user_input is unavailable on this host")

func (QuestionTool) Definition() model.Tool {
	text := map[string]any{"type": "string"}
	option := map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"label", "description"},
		"properties": map[string]any{"label": text, "description": text, "preview": text},
	}
	question := map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"question", "header"},
		"properties": map[string]any{
			"question": text, "header": map[string]any{"type": "string", "maxLength": 12},
			"options":     map[string]any{"type": "array", "minItems": 2, "maxItems": 4, "items": option},
			"multiSelect": map[string]any{"type": "boolean", "default": false},
		},
	}
	return model.Tool{
		Name:        "request_user_input",
		Description: "Ask related questions together. Offer choices or omit options for free text.",
		Parameters: map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"questions"},
			"properties": map[string]any{"questions": map[string]any{"type": "array", "minItems": 1, "maxItems": 4, "items": question}},
		},
	}
}

func (QuestionTool) Concurrent() bool { return false }

func (t QuestionTool) Execute(ctx context.Context, _ string, raw json.RawMessage) (model.ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return model.ToolOutput{}, err
	}
	var input struct {
		Questions []contracts.QuestionPage `json:"questions"`
	}
	raw, err := PrepareToolArguments(t.Definition(), raw)
	if err != nil {
		return model.ToolOutput{}, err
	}
	if err = json.Unmarshal(raw, &input); err != nil {
		return model.ToolOutput{}, err
	}
	seen := map[string]bool{}
	for i := range input.Questions {
		q := &input.Questions[i]
		q.Question, q.Header = strings.TrimSpace(q.Question), strings.TrimSpace(q.Header)
		if q.Question == "" || q.Header == "" || seen[q.Question] {
			return model.ToolOutput{}, errors.New("provide a header and a unique question")
		}
		if q.MultiSelect && len(q.Options) == 0 {
			return model.ToolOutput{}, errors.New("multi-select questions require options")
		}
		seen[q.Question] = true
		labels := map[string]bool{}
		for j := range q.Options {
			option := &q.Options[j]
			option.Label, option.Description = strings.TrimSpace(option.Label), strings.TrimSpace(option.Description)
			if option.Label == "" || option.Description == "" || labels[option.Label] {
				return model.ToolOutput{}, errors.New("provide unique option labels and nonempty descriptions")
			}
			labels[option.Label] = true
		}
	}
	if t.Ask == nil {
		return model.ToolOutput{}, errQuestionUnavailable
	}
	collected, err := t.Ask(ctx, input.Questions)
	if err != nil {
		return model.ToolOutput{}, err
	}
	if err := contracts.ValidateQuestionAnswers(input.Questions, collected); err != nil {
		return model.ToolOutput{}, err
	}
	answers := make(map[string]any, len(collected))
	for i, q := range input.Questions {
		answer := collected[i]
		switch {
		case strings.TrimSpace(answer.Text) != "":
			answers[q.Question] = strings.TrimSpace(answer.Text)
		case q.MultiSelect:
			answers[q.Question] = answer.Options
		default:
			answers[q.Question] = answer.Options[0]
		}
	}
	data := map[string]any{"answers": answers}
	output, err := json.Marshal(data)
	return model.ToolOutput{Text: string(output), Data: data}, err
}
