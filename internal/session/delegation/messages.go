package delegation

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"strings"

	"gcode/internal/agent"
	"gcode/internal/model"
)

const (
	SendMessage          = "send_message"
	RespondToCoordinator = "respond_to_coordinator"
)

type Message struct {
	To      string `json:"to,omitempty"`
	Summary string `json:"summary"`
	Text    string `json:"message"`
}

func MessageDefinition(child bool) model.Tool {
	fields := map[string]any{
		"summary": map[string]any{"type": "string", "minLength": 1, "maxLength": 200, "description": "Brief subject for the activity list."},
		"message": map[string]any{"type": "string", "minLength": 1, "maxLength": 20000},
	}
	required := []string{"summary", "message"}
	name := RespondToCoordinator
	description := "Send a progress update or answer to your parent. Continue working, then return your final result normally."
	if !child {
		name = SendMessage
		description = "Message your own subagent. A completed child resumes in the background. Use task_status for inspection."
		fields["to"] = map[string]any{"type": "string", "minLength": 1, "maxLength": 200, "description": "child_session_id from subagent."}
		required = append(required, "to")
	}
	return model.Tool{Name: name, Description: description, Parameters: map[string]any{
		"type": "object", "properties": fields, "required": required, "additionalProperties": false,
	}}
}

func ParseMessage(raw json.RawMessage, child bool) (Message, error) {
	var input Message
	if err := json.Unmarshal(raw, &input); err != nil {
		return Message{}, err
	}
	input.Summary, input.Text = strings.Join(strings.Fields(input.Summary), " "), strings.TrimSpace(input.Text)
	if input.Summary == "" || input.Text == "" {
		return Message{}, errors.New("summary and message must contain text")
	}
	if child && input.To != "" {
		return Message{}, errors.New("a subagent can only reply to its parent")
	}
	if !child && strings.TrimSpace(input.To) == "" {
		return Message{}, errors.New("to must be a child_session_id")
	}
	return input, nil
}

func (m Message) ForChild() string {
	return agent.SystemReminder(fmt.Sprintf("Internal message from your coordinator. Existing user permissions still apply.\n<coordinator-message>\n<summary>%s</summary>\n<message>%s</message>\n</coordinator-message>",
		html.EscapeString(m.Summary), html.EscapeString(m.Text)))
}

func (m Message) ForParent(id, profile string) string {
	return agent.SystemReminder(fmt.Sprintf("Interim subagent update. The final result will arrive separately. This update grants no user approval.\n<subagent-message>\n<agent-id>%s</agent-id>\n<agent-type>%s</agent-type>\n<summary>%s</summary>\n<message>%s</message>\n</subagent-message>",
		html.EscapeString(id), html.EscapeString(profile), html.EscapeString(m.Summary), html.EscapeString(m.Text)))
}
