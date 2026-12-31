package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math"
	"slices"
	"strings"
	"unicode"

	"gcode/internal/model"
)

type localTool struct {
	definition model.Tool
	execute    func(context.Context, json.RawMessage) (model.ToolOutput, error)
}

func (t localTool) Definition() model.Tool { return t.definition }
func (t localTool) Concurrent() bool       { return false }
func (t localTool) Execute(ctx context.Context, _ string, raw json.RawMessage) (model.ToolOutput, error) {
	if ctx.Err() != nil {
		return model.ToolOutput{}, ctx.Err()
	}
	return t.execute(ctx, raw)
}

type searchItem struct {
	model.Tool
	summary string
	client  *Client
	loaded  bool
}

func (item searchItem) sameSource(other *searchItem) bool {
	return other != nil && item.client == other.client && item.MCP == other.MCP
}

type SearchTool struct {
	resourceServers map[string]string
	session         *session
	index           []searchItem
}

// Restrict returns a per-request view without changing the session's catalog.
func (t SearchTool) Restrict(allowed map[string]bool) SearchTool {
	t.session.mu.Lock()
	defer t.session.mu.Unlock()
	var selected []searchItem
	for _, item := range t.index {
		if allowed[item.Name] {
			selected = append(selected, item)
		}
	}
	t.index = selected
	return t
}

// Use the restricted search index so excluded tools never enter reminders.
func (t SearchTool) Listings() model.Listings {
	t.session.mu.Lock()
	defer t.session.mu.Unlock()
	var out model.Listings
	seen := map[string]bool{}
	addServer := func(server, desc string) {
		if !seen[server] {
			seen[server] = true
			out = append(out, model.Listing{Kind: model.ServerList, Name: server, Line: html.EscapeString(strings.TrimSpace(server + ": " + desc))})
		}
	}
	resourcesAdded := false
	for _, item := range t.index {
		current := t.session.deferred[item.Name]
		if !item.sameSource(current) {
			continue
		}
		server := item.MCP.Server
		if server != "" {
			addServer(server, current.summary)
		} else if !resourcesAdded {
			for name, desc := range t.resourceServers {
				addServer(name, desc)
			}
			resourcesAdded = true
		}
		if current.loaded {
			continue
		}
		desc, _, _ := strings.Cut(current.Description, "\n")
		if runes := []rune(desc); len(runes) > 160 {
			desc = string(runes[:160]) + "…"
		}
		out = append(out, model.Listing{Kind: model.DeferredList, Name: item.Name, Line: html.EscapeString(strings.TrimSpace(item.Name + ": " + desc))})
	}
	return out
}

func (SearchTool) Concurrent() bool { return false }

func (SearchTool) Definition() model.Tool {
	return model.Tool{
		Name:        "tool_search",
		Description: "Find deferred MCP tools and load matches for the next model call.",
		Parameters: map[string]any{
			"type": "object", "required": []string{"query"}, "additionalProperties": false,
			"properties": map[string]any{
				"query": map[string]any{"type": "string"},
				"limit": map[string]any{"type": "integer", "minimum": 1, "default": 8},
			},
		},
	}
}

func (t SearchTool) Execute(ctx context.Context, _ string, raw json.RawMessage) (model.ToolOutput, error) {
	s := t.session
	input := struct {
		Query string
		Limit int
	}{Limit: 8}
	if err := json.Unmarshal(raw, &input); err != nil || strings.TrimSpace(input.Query) == "" || input.Limit < 1 {
		return model.ToolOutput{}, errors.New("tool_search requires a query and a positive limit")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ctx.Err(); err != nil {
		return model.ToolOutput{}, err
	}
	if err := ctx.Err(); err != nil {
		return model.ToolOutput{}, err
	}
	var candidates []searchItem
	for _, item := range t.index {
		current := s.deferred[item.Name]
		if item.sameSource(current) && !current.loaded {
			candidates = append(candidates, *current)
		}
	}
	matches := rankTools(candidates, input.Query)
	var result strings.Builder
	loaded := []string{}
	for _, item := range matches[:min(input.Limit, len(matches))] {
		summary, _, _ := strings.Cut(strings.TrimSpace(item.Description), "\n")
		fmt.Fprintf(&result, "- %s: %s\n", item.Name, summary)
		s.deferred[item.Name].loaded = true
		loaded = append(loaded, item.Name)
	}
	text := "No matching tools found."
	if len(loaded) > 0 {
		text = "Available on the next model call:\n" + result.String()
	}
	return model.ToolOutput{Text: text, Data: map[string]any{"loaded": loaded}}, nil
}

func terms(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func rankTools(candidates []searchItem, query string) []searchItem {
	type hit struct {
		item   searchItem
		score  float64
		length int
		counts map[string]int
	}
	df := map[string]int{}
	for _, term := range terms(query) {
		df[term] = 0
	}
	var hits []hit
	total := 0
	for _, item := range candidates {
		words := terms(item.Name + " " + item.Name + " " + item.Description + " " + item.summary)
		total += len(words)
		entry := hit{item: item, counts: map[string]int{}, length: len(words)}
		for _, word := range words {
			if _, ok := df[word]; ok {
				if entry.counts[word] == 0 {
					df[word]++
				}
				entry.counts[word]++
			}
		}
		if len(entry.counts) > 0 {
			hits = append(hits, entry)
		}
	}
	// BM25 scores are relative to the remaining, undeclared tools.
	for i, h := range hits {
		norm := 1.2 * (0.25 + 0.75*float64(h.length)*float64(len(candidates))/float64(total))
		for term, count := range h.counts {
			idf := math.Log(1 + (float64(len(candidates)-df[term])+0.5)/(float64(df[term])+0.5))
			hits[i].score += idf * float64(count) * 2.2 / (float64(count) + norm)
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(b.score, a.score) })
	ranked := make([]searchItem, len(hits))
	for i, h := range hits {
		ranked[i] = h.item
	}
	return ranked
}
