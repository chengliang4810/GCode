package model

import "slices"

// Start indexes the rendered System string in bytes. Prompt data can contain
// arbitrary text, so cache boundaries never depend on an in-band sentinel.
type SystemSection struct {
	Kind    string `json:"kind"`
	Source  string `json:"source,omitempty"`
	Start   int    `json:"start"`
	Dynamic bool   `json:"dynamic,omitempty"`
}

func (r *Request) SetSystem(source, text string) {
	r.System = text
	r.Sections = []SystemSection{{Kind: "system", Source: source}}
}

// SectionText includes the separator before the next section so that the
// individual estimates add up to the entire prompt.
func (r Request) SectionText(index int) (string, bool) {
	if index < 0 || index >= len(r.Sections) {
		return "", false
	}
	start, end := r.Sections[index].Start, len(r.System)
	if index+1 < len(r.Sections) {
		end = r.Sections[index+1].Start
	}
	if start < 0 || end < start || end > len(r.System) || (index == 0 && start != 0) {
		return "", false
	}
	return r.System[start:end], true
}

// Prompt is the small, durable request prefix used by manual compaction. It
// owns definitions only; it does not duplicate history or retain tool objects.
type Prompt struct {
	// CacheRoot follows the copied conversation prefix across forks.
	CacheRoot string          `json:"cacheRoot,omitempty"`
	System    string          `json:"system"`
	Sections  []SystemSection `json:"sections,omitempty"`
	Tools     []Tool          `json:"tools"`
	Effort    string          `json:"effort"`
}

func ClonePrompt(prompt Prompt) Prompt {
	tools := make([]Tool, len(prompt.Tools))
	for i, tool := range prompt.Tools {
		tools[i] = tool
		tools[i].Parameters, _ = clonePromptValue(tool.Parameters).(map[string]any)
	}
	prompt.Sections = slices.Clone(prompt.Sections)
	prompt.Tools = tools
	return prompt
}

func clonePromptValue(value any) any {
	switch value := value.(type) {
	case map[string]any:
		copy := make(map[string]any, len(value))
		for key, item := range value {
			copy[key] = clonePromptValue(item)
		}
		return copy
	case []any:
		copy := make([]any, len(value))
		for i, item := range value {
			copy[i] = clonePromptValue(item)
		}
		return copy
	case []string:
		return append([]string(nil), value...)
	default:
		return value
	}
}

// ContextKey invalidates usage anchors when the selected provider, model or
// effort changes. Credentials remain inside a one-way scope digest.
func ContextKey(provider Provider, selected Model, effort string) string {
	return continuationScope(provider, selected) + ":" + effort
}

// OutputLimit is the value actually sent by the protocol adapter. Zero means
// the service owns the default, so the host can only reserve an estimate.
func (m Model) OutputLimit(protocol Protocol) int {
	if m.MaxOutput == 0 && protocol == Messages {
		return 8192
	}
	return m.MaxOutput
}

// RequestOutputLimit keeps the configured capability separate from the
// amount a single request is allowed to generate.
func (m Model) RequestOutputLimit(protocol Protocol, summary bool) int {
	limit := m.OutputLimit(protocol)
	if summary {
		const summaryLimit = 16_000
		if limit <= 0 {
			return summaryLimit
		}
		return min(limit, summaryLimit)
	}
	return min(limit, 64_000)
}

// AutomaticSummaryOutputLimit reserves room for input even on small windows.
func AutomaticSummaryOutputLimit(window, maxOutput int) int {
	limit := 4096
	if maxOutput > 0 {
		limit = min(limit, maxOutput)
	}
	if window > 0 {
		limit = min(limit, max(1, window/4))
	}
	return limit
}

func (m Model) automaticSummaryEffort(current string) string {
	if (current == "none" || current == "minimal") && slices.Contains(m.ReasoningLevels, current) {
		return current
	}
	for _, level := range []string{"low", "minimal", "none", "medium", "high", "xhigh", "max"} {
		if slices.Contains(m.ReasoningLevels, level) {
			return level
		}
	}
	return ""
}
