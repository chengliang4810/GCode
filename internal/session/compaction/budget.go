package compaction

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

type Limits struct {
	Window    int
	MaxOutput int
	ModelKey  string
}

const (
	ReserveTokens    = 16_384
	KeepRecentTokens = 20_000
	imageCharacters  = 4_800
)

func (l Limits) Threshold() int {
	return l.Window - min(ReserveTokens, l.Window/2)
}

func characters(text string) int {
	units := 0
	for _, r := range text {
		units++
		if r > 0xffff {
			units++
		}
	}
	return units
}

func messageTokens(m model.Message) int {
	n := characters(m.Text) + characters(m.Reasoning) + len(m.Images)*imageCharacters
	for _, c := range m.Calls {
		n += characters(c.Name) + characters(c.Arguments)
	}
	return (n + 3) / 4
}

func estimateMessages(messages []model.Message) int {
	total := 0
	for _, m := range messages {
		total += messageTokens(m)
	}
	return total
}

func promptTokens(request model.Request) int {
	n := characters(request.System)
	if len(request.Tools) > 0 {
		data, _ := json.Marshal(request.Tools)
		n += characters(string(data))
	}
	return (n + 3) / 4
}

func Estimate(request model.Request) int {
	return promptTokens(request) + estimateMessages(request.History)
}

func RecordUsage(request model.Request, result *model.Result, key string) {
	u := result.Usage
	if !u.Known || u.Input+u.Output <= 0 {
		return
	}
	history := request.History
	result.Message.ContextUsage = &model.ContextUsage{
		Known: true, InputTokens: u.Input, OutputTokens: u.Output, ModelKey: key,
		HistoryLength: len(history), PromptTokens: promptTokens(request),
		HistoryHash: historyHash(append(history[:len(history):len(history)], result.Message)),
	}
}

func historyHash(history []model.Message) string {
	h := sha256.New()
	encoder := json.NewEncoder(h)
	for _, m := range history {
		if err := encoder.Encode(model.Message{Role: m.Role, Text: m.Text, Reasoning: m.Reasoning, Calls: m.Calls,
			CallID: m.CallID, IsError: m.IsError, Continuation: m.Continuation}); err != nil {
			return ""
		}
		for _, image := range m.Images {
			h.Write([]byte(image.ContentHash()))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func Measure(request model.Request, limits Limits) (pressure int, source string, reportedInput int) {
	reason := "no measured usage"
	for i := len(request.History) - 1; i >= 0; i-- {
		anchor := request.History[i].ContextUsage
		if anchor == nil || !anchor.Known || anchor.InputTokens+anchor.OutputTokens <= 0 {
			continue
		}
		// Compaction, prepended input, model changes or changed prompt/tools
		// invalidate the old count. Input already includes cached tokens.
		if anchor.HistoryLength != i || anchor.ModelKey != limits.ModelKey {
			reason = "missing usage or model/position changed"
			break
		}
		if anchor.HistoryHash == "" || anchor.HistoryHash != historyHash(request.History[:i+1]) {
			reason = "unverified or changed history"
			break
		}
		n := anchor.InputTokens + anchor.OutputTokens + estimateMessages(request.History[i+1:])
		n += promptTokens(request) - anchor.PromptTokens
		return max(0, n), "provider usage plus changes", anchor.InputTokens
	}
	return Estimate(request), reason, 0
}

func NeedsBaseline(history []model.Message) bool {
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
