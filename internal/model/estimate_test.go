package model

import "testing"

func TestInputBreakdownMatchesContextEstimates(t *testing.T) {
	const prefix = "中文😀\n\n"
	r := Request{
		System:   prefix + "goal",
		Sections: []SystemSection{{Kind: "project", Source: "AGENTS.md"}, {Kind: "goal", Start: len(prefix), Dynamic: true}},
		Tools:    []Tool{{Name: "read", Description: "read files", Parameters: map[string]any{"type": "object"}}},
		History: []Message{
			{Role: "user", UserInput: true, Text: "earlier"},
			{Role: "assistant", Text: "ok", Reasoning: "checking"},
			{Role: "user", UserInput: true, Text: "新😀", Images: []Image{{MIME: "image/png"}}},
			{Role: "assistant", Calls: []Call{{Name: "read", Arguments: "{}"}}},
			{Role: "tool", Text: "tool output"},
			{Role: "user", Text: "<system-reminder>hint</system-reminder>"},
		},
	}
	parts := r.inputBreakdown()
	if len(parts) != 5 || parts[0].Source != "AGENTS.md" || parts[0].Tokens != 2 || !parts[1].Dynamic || parts[2].Kind != "definitions" || parts[3].Kind != "history" || parts[4].Kind != "input" || parts[4].Tokens != 1201 {
		t.Fatalf("unexpected attribution: %+v", parts)
	}
	want := r.EstimatedPromptTokens()
	for _, msg := range r.History {
		want += msg.EstimatedTokens()
	}
	total := 0
	for _, part := range parts {
		total += part.Tokens
	}
	if total != want {
		t.Fatalf("estimated %d tokens, parts total %d", want, total)
	}
}

func TestInputBreakdownForAuxiliaryAndAutomaticRequests(t *testing.T) {
	r := Request{History: []Message{{Role: "user", Text: "title request"}}}
	r.SetSystem("host/title_prompt.md", "Title")
	parts := r.inputBreakdown()
	if len(parts) != 2 || parts[0].Source != "host/title_prompt.md" || parts[1].Kind != "input" {
		t.Fatal(parts)
	}
	r.Sections = []SystemSection{{Kind: "base"}}
	r.History[0].Text = "<system-reminder>resume</system-reminder>"
	parts = r.inputBreakdown()
	if len(parts) != 2 || parts[1].Kind != "history" {
		t.Fatal(parts)
	}
	r.Sections = []SystemSection{{Kind: "bad", Start: len(r.System) + 1}}
	if parts := r.inputBreakdown(); len(parts) == 0 || parts[0].Kind != "system" {
		t.Fatal(parts)
	}
}

func TestContextSourcesAccountForPromptToolsAndHistory(t *testing.T) {
	r := Request{
		System: "secret instructions", Sections: []SystemSection{{Kind: "project", Source: "private/AGENTS.md"}},
		Tools: []Tool{{Name: "read", Description: "never expose"}, {Name: "search", MCP: MCPToolIdentity{Server: "docs", QualifiedName: "docs/search"}}},
		History: []Message{
			{Role: "user", Text: "secret text", UserInput: true, Listings: Listings{{Kind: SkillList, Name: "demo", Line: "skill hints"}}},
			{Role: "assistant", Calls: []Call{{ID: "r", Name: "read", Arguments: "secret path"}}},
			{Role: "tool", CallID: "r", Text: "secret result"},
			{Role: "user", Summary: true, Text: "summary contents"},
		},
	}
	want := r.EstimatedPromptTokens()
	for _, m := range r.History {
		want += m.EstimatedTokens()
	}
	names := map[string]bool{"project/AGENTS.md": true, "tools/read": true, "mcp/docs/search": true, "skills/listing": true, "messages/user": true, "messages/assistant": true, "results/read": true, "messages/summary": true}
	sum := 0
	for _, part := range r.ContextSources() {
		k := part.Kind + "/" + part.Name
		if !names[k] || part.Tokens <= 0 {
			t.Fatalf("unexpected source %+v", part)
		}
		delete(names, k)
		sum += part.Tokens
	}
	if len(names) != 0 || sum != want {
		t.Fatalf("missing sources %v, got %d, want %d", names, sum, want)
	}
}
