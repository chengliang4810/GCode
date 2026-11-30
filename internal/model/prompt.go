package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"gcode/internal/privacy"
)

// Prompt is the small, durable request prefix used by manual compaction. It
// owns definitions only; it does not duplicate history or retain tool objects.
type Prompt struct {
	System string `json:"system"`
	Tools  []Tool `json:"tools"`
	Effort string `json:"effort"`
}

func ClonePrompt(prompt Prompt) Prompt {
	tools := make([]Tool, len(prompt.Tools))
	for i, tool := range prompt.Tools {
		tools[i] = tool
		tools[i].Parameters, _ = clonePromptValue(tool.Parameters).(map[string]any)
	}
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

// ContextKey invalidates usage anchors when the selected tokenizer, effort or
// effective privacy policy changes. Credentials and the policy remain inside a
// one-way scope digest.
func ContextKey(provider Provider, selected Model, effort string, settings privacy.Settings) string {
	return privacyScope(continuationScope(provider, selected)+":"+effort, settings)
}

func privacyScope(scope string, settings privacy.Settings) string {
	if !settings.Enabled {
		return scope
	}
	// Notifications only control local UI feedback, not masking or replay.
	settings.Notify = false
	data, _ := json.Marshal(settings)
	sum := sha256.Sum256(append([]byte(scope), data...))
	return hex.EncodeToString(sum[:])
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
