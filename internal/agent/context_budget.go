package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"gcode/internal/model"
)

// ErrContextBudget means the last verified input already filled the
// configured window and a smaller working context could not be prepared.
var ErrContextBudget = errors.New("input already reached the configured context window")

type ContextLimits struct {
	Window    int
	MaxOutput int
	ModelKey  string
}

func promptHash(request model.Request) string {
	data, err := json.Marshal(struct {
		System string
		Tools  []model.Tool
		Effort string
	}{request.System, request.Tools, request.Effort})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func estimateMessages(messages []model.Message) int {
	characters := 0
	for _, message := range messages {
		characters += len(message.Text) + len(message.Reasoning)
		for _, call := range message.Calls {
			characters += len(call.Name) + len(call.Arguments)
		}
		for _, image := range message.Images {
			pixels := int64(max(image.Width, 0)) * int64(max(image.Height, 0))
			characters += 2 * int(1024+min(pixels/256, 16384))
		}
	}
	return characters/2 + len(messages)*16
}

// EstimateContextTokens estimates input size before any provider has measured it.
func EstimateContextTokens(request model.Request) int { return contextTokens(request) }

func contextTokens(request model.Request) int {
	// UTF-8 bytes keep the fallback conservative for CJK and other multibyte
	// text. Provider-reported usage remains the authoritative baseline.
	characters := len(request.System)
	for _, tool := range request.Tools {
		parameters, _ := json.Marshal(tool.Parameters)
		characters += len(tool.Description) + len(tool.Name) + len(parameters)
	}
	return characters/2 + estimateMessages(request.History)
}

func contextPressure(request model.Request, limits ContextLimits) int {
	n, _, _ := measureContext(request, limits)
	return n
}

// Include model-visible content, not host bookkeeping such as context refs.
func historyHash(history []model.Message) string {
	h := sha256.New()
	encoder := json.NewEncoder(h)
	for _, m := range history {
		if err := encoder.Encode(model.Message{Role: m.Role, Text: m.Text, Reasoning: m.Reasoning, Calls: m.Calls,
			CallID: m.CallID, IsError: m.IsError, Images: m.Images, Continuation: m.Continuation}); err != nil {
			return ""
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func measureContext(request model.Request, limits ContextLimits) (pressure int, source string, reportedInput int) {
	reason := "no measured usage"
	for i := len(request.History) - 1; i >= 0; i-- {
		anchor := request.History[i].ContextUsage
		if anchor == nil {
			continue
		}
		// Compaction, prepended input, model changes or changed prompt/tools
		// invalidate the old count. Input already includes cached tokens.
		if !anchor.Known || anchor.HistoryLength != i || anchor.ModelKey != limits.ModelKey {
			reason = "missing usage or model/position changed"
			break
		}
		if anchor.HistoryHash == "" || anchor.HistoryHash != historyHash(request.History[:i+1]) {
			reason = "unverified or changed history"
			break
		}
		n := anchor.InputTokens + anchor.OutputTokens + estimateMessages(request.History[i+1:])
		if anchor.PromptHash != promptHash(request) {
			n += contextTokens(model.Request{System: request.System, Tools: request.Tools}) - anchor.PromptTokens
		}
		if anchor.Estimated {
			return max(0, n), "fold checkpoint plus changes", 0
		}
		return max(0, n), "provider usage plus changes", anchor.InputTokens
	}
	return contextTokens(request), reason, 0
}

func compactThreshold(limits ContextLimits) int {
	output := limits.MaxOutput
	if output <= 0 {
		output = limits.Window / 20
	}
	// Adapters actually send the configured output limit. Reserve it in
	// full instead of assuming a large configured limit will not be used.
	output = min(output, max(0, limits.Window-1))
	return max(1, limits.Window-output-compactGrowthReserve(limits.Window))
}

func compactGrowthReserve(window int) int { return min(16_000, window/20) }

func needsCompactionBaseline(history []model.Message) bool {
	if len(history) == 0 || !history[0].Summary {
		return false
	}
	for i, message := range history {
		if message.ContextUsage != nil && message.ContextUsage.HistoryLength == i {
			return false
		}
	}
	return true
}
