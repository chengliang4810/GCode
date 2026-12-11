package contracts

import (
	"slices"
	"strings"
)

var reasoningLevelOrder = []string{"minimal", "low", "medium", "high", "xhigh", "max"}

func normalizeReasoningLevel(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "extra high" {
		return "xhigh"
	}
	return value
}

// MatchReasoningLevel chooses a supported effort. A positive request matches
// exactly, then the nearest supported level above it, then below it. none is a
// separate opt-in and never participates in up/down matching. An empty request
// selects the minimum positive level; it never turns into none.
func MatchReasoningLevel(levels []string, requested string) (string, bool) {
	available := make(map[string]bool, len(levels))
	for _, level := range levels {
		level = normalizeReasoningLevel(level)
		if level == "none" || slices.Contains(reasoningLevelOrder, level) {
			available[level] = true
		}
	}
	requested = normalizeReasoningLevel(requested)
	if requested == "none" {
		if available["none"] {
			return "none", true
		}
		return "", false
	}
	if requested == "" {
		for _, level := range reasoningLevelOrder {
			if available[level] {
				return level, true
			}
		}
		return "", false
	}
	index := slices.Index(reasoningLevelOrder, requested)
	if index < 0 {
		return "", false
	}
	for _, level := range reasoningLevelOrder[index:] {
		if available[level] {
			return level, true
		}
	}
	for i := index - 1; i >= 0; i-- {
		if available[reasoningLevelOrder[i]] {
			return reasoningLevelOrder[i], true
		}
	}
	return "", false
}
