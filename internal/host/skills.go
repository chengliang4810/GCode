package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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

// Reconcile saved listings against the current project, model budget and skill metadata.
// A listing is attached to its original input while the entry is still available.
func (s *turnSkills) update(req *model.Request) string {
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
		return ""
	}
	pinned, normal := s.catalog.SkillLines("", s.fork, s.budget)
	s.pinned = strings.Join(pinned, "\n")
	pending := make(map[string]bool, len(normal))
	for _, line := range normal {
		pending[line] = true
	}
	cloned := false
	for i, m := range req.History {
		if m.SkillListing == "" {
			continue
		}
		var kept []string
		for line := range strings.SplitSeq(m.SkillListing, "\n") {
			if pending[line] {
				kept = append(kept, line)
				delete(pending, line)
			}
		}
		if text := strings.Join(kept, "\n"); text != m.SkillListing {
			if !cloned {
				req.History = slices.Clone(req.History)
				cloned = true
			}
			req.History[i].SkillListing = text
		}
	}
	var added []string
	for _, line := range normal {
		if pending[line] {
			added = append(added, line)
		}
	}
	return strings.Join(added, "\n")
}

// Store metadata on the last input/result without changing transcript indices.
func withSkillListing(history []model.Message, delta string) []model.Message {
	if len(history) == 0 {
		return history
	}
	out := slices.Clone(history)
	last := &out[len(out)-1]
	if last.SkillListing != "" {
		last.SkillListing += "\n"
	}
	last.SkillListing += delta
	return out
}

// Only the wire request sees reminders. Keep user input last and tool results adjacent to their calls.
func skillMessages(history []model.Message) []model.Message {
	var out []model.Message
	start := 0
	for i, msg := range history {
		if msg.SkillListing == "" {
			continue
		}
		if out == nil {
			out = make([]model.Message, 0, len(history)+1)
		}
		out = append(out, history[start:i]...)
		notice := agent.ReminderMessage("<available_skills>\n" + msg.SkillListing + "\n</available_skills>")
		msg.SkillListing = ""
		if msg.Role == "user" && !msg.Summary {
			out = append(out, notice, msg)
		} else {
			out = append(out, msg, notice)
		}
		start = i + 1
	}
	if start == 0 {
		return history
	}
	return append(out, history[start:]...)
}

func (s *turnSkills) attach(t *turn, req *model.Request) string {
	delta := s.update(req)
	if delta == "" {
		return s.pinned
	}
	e, id := t.live.core, t.session.ID
	e.mu.Lock()
	defer e.mu.Unlock()
	transcript := e.journal.Transcripts[id]
	if transcript == nil || e.runs[id] != t.live.run {
		return s.pinned
	}
	transcript.History = withSkillListing(transcript.History, delta)
	transcript.Context = withSkillListing(transcript.Context, delta)
	if n := len(transcript.Context); n > 0 && transcript.Context[n-1].UserInput {
		t.live.run.SideChat.ReplaceInput(transcript.Context[n-1])
	}
	e.journal.MarkDirty(id)
	req.History = withSkillListing(req.History, delta)
	return s.pinned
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
