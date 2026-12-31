package compaction

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"

	"gcode/internal/model"
)

//go:embed summary_prompt.md
var summaryPrompt string

//go:embed automatic_prompt.md
var automaticPrompt string

//go:embed partial_prompt.md
var partialPrompt string

//go:embed update_prompt.md
var updatePrompt string

type Model interface {
	Stream(context.Context, model.Request, func(model.Delta) error) (model.Result, error)
}

var ErrTooShort = errors.New("not enough history to compact")

func Compact(ctx context.Context, client Model, req model.Request, limits Limits, automatic bool) ([]model.Message, error) {
	keep := KeepRecentTokens
	if limits.Window > 0 {
		keep = min(keep, max(1, (limits.Threshold()-req.EstimatedPromptTokens())/2))
	}
	s, ok := prepare(req.History, keep)
	if !ok {
		return nil, ErrTooShort
	}
	if automatic && limits.Window > 0 && Estimate(model.Request{System: req.System, Tools: req.Tools, History: s.result}) >= limits.Window {
		return nil, errors.New("protected context cannot fit in the model window")
	}

	summary, err := summarize(ctx, client, req, limits, s)
	if err != nil {
		return nil, err
	}
	s.result[0].Text = "Earlier conversation summary:\n" + summary + s.result[0].Text
	return s.result, nil
}

func summarize(ctx context.Context, client Model, req model.Request, limits Limits, s segment) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	prompt := strings.TrimSpace(summaryPrompt)
	if s.partial {
		prompt += " " + strings.TrimSpace(partialPrompt)
	}
	if s.previous {
		prompt += " " + strings.TrimSpace(updatePrompt)
	}
	// Keep the exact prefix through the last archived message. The retained
	// tail is replayed after the summary and must not be summarized twice.
	req.ContextChange = "summary"
	req.RequiredTool = ""
	req.History = append(s.prefix, model.Message{Role: "user", Text: prompt})
	if limits.Window <= 0 || Estimate(req) < limits.Window {
		text, err := streamSummary(ctx, client, req)
		if !model.IsContextOverflow(err) {
			return text, err
		}
	}

	// A provider can reject even a locally fitting estimate. Only a context
	// overflow warrants a second, bounded request without the original prefix.
	req.Tools = nil
	req.BoundedSummary = true
	req.SetSystem("session/compaction/automatic_prompt.md", strings.TrimSpace(automaticPrompt))
	budget := summaryHistoryBytes
	if limits.Window > 0 {
		reserve := model.BoundedSummaryOutputLimit(limits.Window, limits.MaxOutput)
		available := limits.Window - reserve - req.EstimatedPromptTokens() - model.EstimatedTextTokens(prompt) - 128
		if available < 128 {
			return "", ErrContextBudget
		}
		budget = min(budget, 4*available)
	}
	history := s.prefix
	prior := ""
	if s.previous {
		prior = summaryExcerpt(history[0].Text, budget/2) + "\n\n"
		history = history[1:]
	}
	req.History = []model.Message{{Role: "user", Text: prior + compactionSummaryTranscript(history, budget-len(prior)) + "\n\n" + prompt}}
	return streamSummary(ctx, client, req)
}

// Stream directly, outside the agent loop. Tool schemas are cache input only.
func streamSummary(ctx context.Context, client Model, req model.Request) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, model.RequestTimeout)
	defer cancel()
	result, err := client.Stream(ctx, req, nil)
	if err != nil {
		return "", fmt.Errorf("context summary: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(result.Message.Calls) > 0 || result.Stop == model.StopTools {
		return "", errors.New("context summary requested tool execution")
	}
	text := strings.TrimSpace(result.Message.Text)
	if text == "" {
		return "", errors.New("context summary was empty")
	}
	return text, nil
}
