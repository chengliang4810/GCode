package model

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// ContextSource contains only attribution metadata, never message or tool payloads.
type ContextSource struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Tokens int    `json:"tokens"`
}

func (r Request) ContextSources() []ContextSource {
	var sources []ContextSource
	index := make(map[[2]string]int)
	add := func(kind, name string, n int) {
		if n <= 0 {
			return
		}
		key := [2]string{kind, name}
		if i, ok := index[key]; ok {
			sources[i].Tokens += n
			return
		}
		index[key] = len(sources)
		sources = append(sources, ContextSource{kind, name, n})
	}
	parts, units := r.systemParts()
	for _, p := range parts {
		kind := "system"
		name := p.Kind
		if p.Source != "" {
			name = filepath.Base(p.Source)
		}
		switch p.Kind {
		case "global", "project":
			kind = p.Kind
		case "memory", "memory_rules":
			kind = "memory"
		case "skills", "mcp":
			kind = p.Kind
		}
		add(kind, name, p.Tokens)
	}
	for i, t := range r.Tools {
		before := (units + 3) / 4
		raw, err := json.Marshal(t)
		if err != nil {
			continue
		}
		units += textUnits(string(raw)) + 1
		if i == 0 {
			units++
		}
		kind := "tools"
		if t.MCP.Server != "" {
			kind = "mcp"
		}
		add(kind, t.RuleName(), (units+3)/4-before)
	}
	calls := map[string]string{}
	for _, m := range r.History {
		for _, c := range m.Calls {
			calls[c.ID] = c.Name
		}
		n := m.EstimatedTokens()
		for _, entry := range m.Listings {
			kind := "system"
			if entry.Kind == SkillList {
				kind = "skills"
			} else if entry.Kind == ServerList || entry.Kind == DeferredList {
				kind = "mcp"
			}
			text := entry.Line + entry.Name
			if entry.Kind == InstructionList {
				text = Listings{entry}.Text()
			}
			listing := min(n, EstimatedTextTokens(text))
			add(kind, "listing", listing)
			n -= listing
		}
		switch {
		case m.Summary:
			add("messages", "summary", n)
		case m.Role == "tool":
			name := calls[m.CallID]
			if name == "skill" {
				add("skills", "skill", n)
			} else {
				add("results", name, n)
			}
		case m.Role == "user" && !m.UserInput && strings.HasPrefix(m.Text, "<system-reminder>"):
			add("messages", "reminder", n)
		default:
			add("messages", m.Role, n)
		}
	}
	return sources
}
