package goal

import (
	"errors"
	"strings"

	"gcode/internal/contracts"
)

func Parse(send contracts.SendMessage) (*contracts.UpdateGoal, error) {
	prompt := send.Text
	if body, selected := stripSelectedCommand(prompt, "goal"); selected {
		prompt = "/goal " + strings.TrimSpace(body)
	}
	text := strings.TrimSpace(contracts.PlainPrompt(prompt))
	if fields := strings.Fields(text); len(fields) == 0 || fields[0] != "/goal" {
		return nil, nil
	}
	if send.PlanMode {
		return nil, errors.New("exit plan mode before running a goal")
	}
	if len(send.Attachments) > 0 {
		return nil, errors.New("goal commands do not support attachments")
	}
	command := &contracts.UpdateGoal{SessionID: send.SessionID, RequestID: send.RequestID}
	remainder := strings.TrimSpace(strings.TrimPrefix(text, "/goal"))
	switch remainder {
	case "":
		return command, nil
	case "pause":
		command.Action = contracts.GoalPause
	case "resume":
		command.Action = contracts.GoalResume
	case "clear":
		command.Action = contracts.GoalClear
	default:
		input := &contracts.GoalInput{Objective: remainder, InputText: send.Text}
		var objective strings.Builder
		for _, part := range contracts.ParsePrompt(prompt) {
			if part.Reference != nil && part.Reference.Kind != "command" {
				input.References = append(input.References, *part.Reference)
				objective.WriteString(part.Reference.Label)
			} else if part.Reference != nil {
				objective.WriteString(part.Reference.Value())
			} else {
				objective.WriteString(part.Text)
			}
		}
		input.Objective = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(objective.String()), "/goal"))
		kind := contracts.GoalSet
		if fields := strings.Fields(input.Objective); len(fields) > 0 && fields[0] == "replace" {
			kind = contracts.GoalReplace
			input.Objective = strings.TrimSpace(strings.TrimPrefix(input.Objective, "replace"))
		}
		command.Action, command.Goal = kind, input
		return command, input.Validate()
	}
	return command, nil
}

func stripSelectedCommand(text, name string) (string, bool) {
	var body strings.Builder
	selected := false
	for _, part := range contracts.ParsePrompt(text) {
		if ref := part.Reference; ref != nil && ref.Kind == "command" && ref.ID == name {
			selected = true
			continue
		}
		body.WriteString(text[part.Start:part.End])
	}
	return body.String(), selected
}

func Prepare(input contracts.GoalInput) (display, resources string, err error) {
	var selected strings.Builder
	for _, ref := range input.References {
		markup := ref.Markdown()
		parts := contracts.ParsePrompt(markup)
		if ref.Kind == "command" || len(parts) != 1 || parts[0].Reference == nil || *parts[0].Reference != ref {
			return "", "", errors.New("invalid goal resource reference ID")
		}
		selected.WriteString(markup + " ")
	}

	resources = "/goal " + selected.String()
	display = input.InputText
	if display == "" {
		label := contracts.PromptReference{Kind: "command", ID: "goal", Label: "Goal"}
		display = strings.TrimSpace(label.Markdown() + " " + strings.TrimSpace(input.Objective) + " " + selected.String())
	}
	return display, resources, nil
}
