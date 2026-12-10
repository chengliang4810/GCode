package contracts

import (
	"context"
	"slices"
	"strings"
)

type PromptAssistanceKind string

const (
	PredictNextPrompt PromptAssistanceKind = "predict"
	OptimizeDraft     PromptAssistanceKind = "optimize"
)

type PromptAssistanceRequest struct {
	Kind         PromptAssistanceKind `json:"kind"`
	SessionID    string               `json:"sessionId,omitempty"`
	TurnID       string               `json:"turnId,omitempty"`
	Conversation string               `json:"conversation,omitempty"`
	Draft        string               `json:"draft,omitempty"`
	Guidance     string               `json:"guidance,omitempty"`
	Model        ModelSelection       `json:"model,omitempty"`
}

type PromptAssistanceResult struct {
	Suggestions []string `json:"suggestions,omitempty"`
	Text        string   `json:"text,omitempty"`
}

// onText receives the accumulated visible text of one candidate, including resets after a retry.
type PromptAssistanceService interface {
	AssistPrompt(context.Context, PromptAssistanceRequest, func(string) error) (PromptAssistanceResult, error)
}

type OptimizePreset struct {
	Name     string `json:"name"`
	Guidance string `json:"guidance"`
}

type PromptOptimizerSettings struct {
	ModelID             string           `json:"modelId,omitempty"`
	Guidance            string           `json:"guidance,omitempty"`
	ChoosePreset        bool             `json:"choosePreset,omitempty"`
	Presets             []OptimizePreset `json:"presets"`
	ResultCount         int              `json:"resultCount,omitempty"`
	ExcludeConversation bool             `json:"excludeConversation,omitempty"`
}

func (s PromptOptimizerSettings) Count() int { return min(5, max(1, s.ResultCount)) }

const RewriteContextLimit = 4000

// RewriteConversation captures the visible conversation when the user clicks Optimize.
func RewriteConversation(messages []Message) string {
	var lines []string
	remaining := RewriteContextLimit
	for i := len(messages) - 1; i >= 0 && len(lines) < 6 && remaining >= 200; i-- {
		m := messages[i]
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		runes := []rune(strings.TrimSpace(DisplayPrompt(MessageText(m))))
		if len(runes) == 0 {
			continue
		}
		prefix := "[" + m.Role + "]\n"
		room := min(1500, remaining-len(prefix)-2)
		if len(runes) > room {
			head := (room - 3) * 3 / 5
			runes = []rune(string(runes[:head]) + "\n…\n" + string(runes[len(runes)-(room-3-head):]))
		}
		lines = append(lines, prefix+string(runes))
		remaining -= len(prefix) + len(runes) + 2
	}
	slices.Reverse(lines)
	return strings.Join(lines, "\n\n")
}
