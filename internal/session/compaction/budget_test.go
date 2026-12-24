package compaction

import (
	"encoding/json"
	"strings"
	"testing"

	"gcode/internal/model"
)

func TestContextFallbackAccountsForMultibyteText(t *testing.T) {
	ascii := Estimate(model.Request{System: "abcd"})
	chinese := Estimate(model.Request{System: "中文中文"})
	if chinese != ascii || chinese != 1 || Estimate(model.Request{System: "中文中文A"}) != 2 {
		t.Fatalf("unexpected character estimate: ascii=%d chinese=%d", ascii, chinese)
	}
}

func TestPredictiveCompactionCannotFitAnOversizedProtectedTail(t *testing.T) {
	history := []model.Message{{Role: "user", Text: "first task", UserInput: true}}
	for range 12 {
		history = append(history, model.Message{Role: "assistant", Text: "previous work"})
	}
	history = append(history, model.Message{Role: "user", Text: strings.Repeat("中文", 5000), UserInput: true})
	request := model.Request{History: history}
	limits := Limits{Window: 2000, MaxOutput: 100}
	view, err := Compact(t.Context(), nil, request, limits, true)
	if err == nil || !strings.Contains(err.Error(), "protected context") || view != nil {
		t.Fatalf("expected the planner to reject the fold, got %d messages and error %v", len(view), err)
	}
}

func TestContextPressureUsesReportedInputIncludingCacheOnlyOnce(t *testing.T) {
	request := model.Request{System: "system", Effort: "low", History: []model.Message{
		{Role: "user", Text: "short"},
		{Role: "assistant", Text: "answer"},
		{Role: "tool", Text: "new result"},
	}}
	request.History[1].ContextUsage = &model.ContextUsage{
		Known: true, InputTokens: 90_000, OutputTokens: 500, HistoryLength: 1, ModelKey: "model",
	}
	request.History[1].ContextUsage.HistoryHash = historyHash(request.History[:2])
	request.History[1].ContextUsage.PromptTokens = Estimate(model.Request{System: request.System})
	data, err := json.Marshal(request.History)
	if err != nil {
		t.Fatal(err)
	}
	var restored []model.Message
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	request.History = restored
	limits := Limits{Window: 100_000, MaxOutput: 16_000, ModelKey: "model"}
	want := 90_500 + estimateMessages(request.History[2:])
	if got := pressure(request, limits); got != want || got <= limits.Threshold() {
		t.Fatalf("reported usage did not govern pressure: got=%d want=%d threshold=%d", got, want, limits.Threshold())
	}
	for _, name := range []string{"unknown usage", "model changed", "prompt changed", "position changed", "same length edit"} {
		t.Run(name, func(t *testing.T) {
			copy := request
			copy.History = model.CloneMessages(request.History)
			switch name {
			case "same length edit":
				copy.History[0].Text = "other"
			case "unknown usage":
				copy.History[1].ContextUsage.Known = false
			case "model changed":
				copy.History[1].ContextUsage.ModelKey = "other"
			case "prompt changed":
				copy.System += "changed"
				if got := pressure(copy, limits); got != want+Estimate(model.Request{System: copy.System})-copy.History[1].ContextUsage.PromptTokens {
					t.Fatalf("changed prompt lost baseline: %d", got)
				}
				return
			case "position changed":
				copy.History[1].ContextUsage.HistoryLength++
			}
			if got := pressure(copy, limits); got != Estimate(copy) {
				t.Fatalf("invalid usage anchor reused: %d", got)
			}
		})
	}
}

func TestCompactionBaselineResetsOnlyUntilNewResponse(t *testing.T) {
	history := []model.Message{{Role: "user", Summary: true}, {Role: "assistant", ContextUsage: &model.ContextUsage{HistoryLength: 9}}}
	if !NeedsBaseline(history) {
		t.Fatal("retained pre-compact usage hid the expected reset")
	}
	history = append(history, model.Message{Role: "assistant", ContextUsage: &model.ContextUsage{HistoryLength: 2}})
	if NeedsBaseline(history) {
		t.Fatal("baseline kept resetting after a new response")
	}
}

func pressure(req model.Request, l Limits) int {
	count, _, _ := Measure(req, l)
	return count
}

func TestDefaultThresholdAndImageEstimate(t *testing.T) {
	if (Limits{Window: 128_000}).Threshold() != 111_616 || (Limits{Window: 8000}).Threshold() != 4000 {
		t.Fatal("incorrect reserve")
	}
	if got := (model.Message{Text: "a", Images: []model.Image{{}}}).EstimatedTokens(); got != 1201 {
		t.Fatalf("got %d", got)
	}
}
