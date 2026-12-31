package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/resources"
	"gcode/internal/session/delegation"
)

type turnSkills struct {
	catalog   *resources.Catalog
	cwd       string
	budget    int
	fork      bool
	visited   map[string]bool
	processed int
	pinned    string
	lines     []string
	source    string
}

func newTurnSkills(c *resources.Catalog, cwd string, window int) *turnSkills {
	budget := 16000
	if window > 0 {
		budget = min(budget, max(512, window/20))
	}
	return &turnSkills{catalog: c, cwd: cwd, budget: budget, visited: map[string]bool{}}
}

func skillPaths(history []model.Message) []string {
	var paths []string
	calls := map[string]string{}
	for _, m := range history {
		if m.Summary {
			paths = append(paths, m.ReadFiles...)
			paths = append(paths, m.ModifiedFiles...)
		}
		for _, call := range m.Calls {
			switch call.Name {
			case "read", "write", "edit":
				var in struct{ Path string }
				if json.Unmarshal([]byte(call.Arguments), &in) == nil && in.Path != "" {
					calls[call.ID] = in.Path
				}
			}
		}
		if m.Role == "tool" {
			if path := calls[m.CallID]; path != "" && !m.IsError {
				paths = append(paths, path)
			}
			delete(calls, m.CallID)
		}
	}
	return paths
}

func (s *turnSkills) update(req *model.Request) {
	start := s.processed
	if start > len(req.History) || req.ContextChange == "compacted" {
		start = 0
	}
	fresh := req.History[start:]
	for _, msg := range fresh {
		if msg.UserInput {
			s.source = msg.SourceText
		}
	}
	s.processed = len(req.History)
	before := len(s.catalog.Skills)
	s.catalog.Discover(s.cwd, skillPaths(fresh), s.visited)
	if start > 0 && before == len(s.catalog.Skills) {
		return
	}
	pinned, normal := s.catalog.SkillLines("", s.fork, s.budget)
	s.pinned = strings.Join(pinned, "\n")
	s.lines = append(pinned, normal...)
}

func userPickedSkill(source, name string) bool {
	for _, part := range contracts.ParsePrompt(source) {
		if ref := part.Reference; ref != nil && ref.Kind == "skill" && ref.ID == name {
			return true
		}
	}
	fields := strings.Fields(source)
	return len(fields) > 0 && fields[0] == "/skill:"+name
}

func (t *turn) skillTool(s *turnSkills, profiles []contracts.SubagentProfile) agent.Tool {
	def := model.Tool{Name: "skill", Description: "Load SKILL.md by exact name with optional args, or use query to find skills by keyword.", Parameters: map[string]any{
		"type": "object", "additionalProperties": false, "properties": map[string]any{
			"skill": map[string]any{"type": "string", "description": "Exact skill name"},
			"args":  map[string]any{"type": "string", "description": "Task or arguments"},
			"query": map[string]any{"type": "string", "description": "Search instead of loading"},
		}}}
	return sessionTool{definition: def, execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
		var in struct{ Skill, Args, Query string }
		if !json.Valid(raw) {
			return model.ToolOutput{}, errors.New("invalid skill arguments")
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&in); err != nil {
			return model.ToolOutput{}, err
		}
		if err := ctx.Err(); err != nil {
			return model.ToolOutput{}, err
		}
		if strings.TrimSpace(in.Query) != "" && in.Skill == "" && in.Args == "" {
			pinned, normal := s.catalog.SkillLines(in.Query, s.fork, min(8000, s.budget))
			text := strings.Join(append(pinned, normal...), "\n")
			if text == "" {
				text = "No matching skills."
			}
			return model.ToolOutput{Text: text}, nil
		}
		if in.Query != "" || in.Skill == "" {
			return model.ToolOutput{}, errors.New("provide skill and optional args, or query alone")
		}
		skill, ok := s.catalog.Skill(in.Skill)
		if !ok {
			return model.ToolOutput{}, fmt.Errorf("skill %q is unavailable", in.Skill)
		}
		body, err := skill.Load(in.Args, skill.Manual && skill.Fork && userPickedSkill(s.source, skill.Name))
		if err != nil {
			return model.ToolOutput{}, err
		}
		if !skill.Fork {
			return model.ToolOutput{Text: body}, nil
		}
		id := skill.Agent
		if id == "" {
			id = "general-purpose"
		}
		for _, profile := range profiles {
			if profile.ID == id && !profile.Disabled {
				return t.live.core.delegate(ctx, t.session.ID, t.live.run, delegation.Batch{Tasks: []delegation.Task{{Profile: profile, Prompt: body}}})
			}
		}
		return model.ToolOutput{}, fmt.Errorf("skill %q cannot run here: subagent %q unavailable", skill.Name, id)
	}}
}
