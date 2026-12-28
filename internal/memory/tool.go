package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

const ToolName = "memory"

type tool struct {
	service   *Service
	projectID string
	sessionID string
	text      string
	changed   func()
	epoch     uint64
}

func (*tool) Concurrent() bool { return false }

func (*tool) Definition() model.Tool { return Definition() }

func Definition() model.Tool {
	return model.Tool{
		Name:        ToolName,
		Description: "Search saved facts, remember an exact user quote, or update/forget one memory by ID.",
		Parameters: map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"action"},
			"properties": map[string]any{
				"action":  map[string]any{"type": "string", "enum": []string{"search", "remember", "update", "forget"}},
				"query":   map[string]any{"type": "string", "description": "Keywords for search."},
				"scope":   map[string]any{"type": "string", "enum": []string{"project", "global"}, "description": "Search both by default. Use the original scope for update or forget."},
				"id":      map[string]any{"type": "string", "description": "Required for update and forget."},
				"content": map[string]any{"type": "string", "maxLength": contracts.MaxMemoryRunes, "description": "Quote one direct fact from the current user message. For updates quote only the new value."},
			},
		},
	}
}

type arguments struct {
	Action  string `json:"action"`
	Query   string `json:"query"`
	Scope   string `json:"scope"`
	ID      string `json:"id"`
	Content string `json:"content"`
}

func (t *tool) Execute(ctx context.Context, _ string, raw json.RawMessage) (model.ToolOutput, error) {
	var args arguments
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if !json.Valid(raw) || decoder.Decode(&args) != nil {
		return model.ToolOutput{}, errors.New("invalid memory arguments")
	}
	if args.Scope != "" && args.Scope != "global" && (args.Scope != "project" || t.projectID == "") {
		return model.ToolOutput{}, errors.New("invalid memory scope")
	}
	output, changed, err := t.run(ctx, args)
	if changed && t.changed != nil {
		t.changed()
	}
	return output, err
}

func (t *tool) run(ctx context.Context, args arguments) (model.ToolOutput, bool, error) {
	s := t.service
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return model.ToolOutput{}, false, err
	}
	if !s.state.Enabled {
		return model.ToolOutput{}, false, errDisabled
	}
	if t.epoch != s.epoch {
		return model.ToolOutput{}, false, errors.New("memory changed, retry in a new turn")
	}
	if args.Action == "search" {
		if strings.TrimSpace(args.Query) == "" || args.Content != "" || args.ID != "" {
			return model.ToolOutput{}, false, errors.New("provide keywords and optional scope for memory search")
		}
		return model.ToolOutput{Text: search(s.state, t.projectID, args.Scope, args.Query)}, false, nil
	}
	cmd, source, err := t.authorize(args, s.state.AutoCapture)
	if err != nil {
		return model.ToolOutput{}, false, err
	}
	id, changed, err := s.editLocked(cmd, source, t.sessionID)
	if changed && (args.Action == "forget" || args.Action == "update") {
		s.epoch++
		t.epoch = s.epoch
	}
	if err != nil {
		return model.ToolOutput{}, changed, err
	}
	status := "Memory saved"
	if !changed {
		status = "Memory already saved"
	} else if cmd.Action == contracts.DeleteMemory {
		status = "Memory forgotten"
	}
	return model.ToolOutput{Text: status + " (" + id + ")"}, changed, nil
}

var (
	globalRequest = regexp.MustCompile(`(?i)全局|所有项目|跨项目|\bglobal(?:ly)?\b|\ball projects\b`)
	replacement   = regexp.MustCompile(`(?i)改[为成]|而是|[,，]\s*改用|\bfrom\b.+?\bto\b`)
)

func (t *tool) authorize(args arguments, auto bool) (contracts.EditMemory, contracts.MemorySource, error) {
	cmd := contracts.EditMemory{ID: args.ID, ProjectID: t.projectID, Content: strings.TrimSpace(args.Content)}
	text := userStatement(t.text)
	if args.Query != "" || text == "" {
		return cmd, "", errUnsafe
	}
	if args.Action == "remember" || args.Action == "update" {
		if !strings.Contains(t.text, cmd.Content) {
			return cmd, "", errors.New("quote one durable fact verbatim from the current user message")
		}
		cmd.Content = strings.TrimRight(cmd.Content, " 。.!！;；")
		if cmd.Content == "" {
			return cmd, "", errors.New("a non-empty memory quote is required")
		}
	}
	if args.Scope == "global" {
		if t.projectID != "" && args.Action != "forget" && !globalRequest.MatchString(text) {
			return cmd, "", errors.New("saving globally requires a user request for global scope")
		}
		cmd.ProjectID = ""
	}
	source := contracts.MemoryUser
	switch args.Action {
	case "forget":
		if !forget.MatchString(text) {
			return cmd, "", errors.New("forget requires an explicit user request")
		}
		cmd.Action = contracts.DeleteMemory
		return cmd, source, cmd.Validate()
	case "update":
		if cmd.ID == "" || !update.MatchString(text) {
			return cmd, "", errors.New("update requires an ID and an explicit user correction")
		}
		if split := replacement.FindStringIndex(text); split != nil {
			text = text[split[1]:]
		}
	case "remember":
		if cmd.ID != "" {
			return cmd, "", errors.New("remember does not accept an ID")
		}
		// Capture already persisted this sentence at admission. A shorter
		// model quote must not create a second entry or change its scope.
		if fact, origin := extract(t.projectID, text); origin == contracts.MemoryUser || (auto && origin == contracts.MemoryPreference) {
			if (args.Scope != "" && fact.ProjectID != cmd.ProjectID) ||
				(!strings.Contains(fact.Content, cmd.Content) && contentKey(fact.Content) != contentKey(cmd.Content)) {
				return cmd, "", errors.New("quote only the stated fact in its original scope")
			}
			return fact, origin, nil
		}
		if !auto || remember.MatchString(text) || forget.MatchString(text) || update.MatchString(text) ||
			cmd.ProjectID != t.projectID || !directQuote(text, cmd.Content) {
			return cmd, "", errors.New("remember requires an explicit user request")
		}
		source = contracts.MemoryModel
	default:
		return cmd, "", errors.New("unknown memory tool action")
	}
	if !strings.Contains(text, cmd.Content) {
		return cmd, "", errors.New("quote one durable fact verbatim from the current user message")
	}
	cmd.Action = contracts.SaveMemory
	return cmd, source, cmd.Validate()
}
