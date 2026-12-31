package model

import (
	"encoding/json"

	"gcode/internal/diagnostics"
)

func textUnits(text string) int {
	units := 0
	for _, r := range text {
		units++
		if r > 0xffff {
			units++
		}
	}
	return units
}

func (m Message) EstimatedTokens() int {
	n := textUnits(m.Text) + textUnits(m.Listings.Text()) + textUnits(m.Reasoning) + len(m.Images)*4800
	for _, c := range m.Calls {
		n += textUnits(c.Name) + textUnits(c.Arguments)
	}
	return (n + 3) / 4
}

func EstimatedTextTokens(text string) int {
	return (textUnits(text) + 3) / 4
}

func (r Request) EstimatedPromptTokens() int {
	units := textUnits(r.System)
	if len(r.Tools) > 0 {
		data, _ := json.Marshal(r.Tools)
		units += textUnits(string(data))
	}
	return (units + 3) / 4
}

func (r Request) systemParts() ([]diagnostics.InputPart, int) {
	parts := make([]diagnostics.InputPart, 0, len(r.Sections)+3)
	units := 0
	for i, section := range r.Sections {
		content, ok := r.SectionText(i)
		if !ok {
			parts = nil
			break
		}
		before := (units + 3) / 4
		units += textUnits(content)
		parts = append(parts, diagnostics.InputPart{Kind: section.Kind, Source: section.Source, Dynamic: section.Dynamic, Tokens: (units+3)/4 - before})
	}
	if len(parts) == 0 && r.System != "" {
		units = textUnits(r.System)
		parts = append(parts, diagnostics.InputPart{Kind: "system", Tokens: (units + 3) / 4})
	}
	return parts, units
}

func (r Request) inputBreakdown() []diagnostics.InputPart {
	parts, units := r.systemParts()
	if len(r.Tools) > 0 {
		parts = append(parts, diagnostics.InputPart{Kind: "definitions", Tokens: r.EstimatedPromptTokens() - (units+3)/4})
	}
	current := -1
	for i := len(r.History) - 1; i >= 0; i-- {
		m := r.History[i]
		if m.UserInput || ((len(r.Sections) == 0 || r.Sections[0].Kind == "system") && m.Role == "user" && !m.Summary) {
			current = i
			break
		}
	}
	history := 0
	for i, m := range r.History {
		if i != current {
			history += m.EstimatedTokens()
		}
	}
	if len(r.History) > 0 && (current < 0 || len(r.History) > 1) {
		parts = append(parts, diagnostics.InputPart{Kind: "history", Tokens: history})
	}
	if current >= 0 {
		parts = append(parts, diagnostics.InputPart{Kind: "input", Tokens: r.History[current].EstimatedTokens()})
	}
	return parts
}
