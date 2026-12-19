package agent

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gcode/internal/model"
	"gcode/internal/session/progress"
)

// Opt in with one text-only session record. Never load account settings,
// execute recorded calls, send the transcript or log its contents.
func TestAutomaticCompactReplay(t *testing.T) {
	path := os.Getenv("GCODE_TEST_COMPACT_RECORD")
	if path == "" {
		t.Skip("no local compaction record")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var record struct {
		Prompt       model.Prompt
		Context      []model.Message
		ContextUsage struct{ Window int }
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	h := record.Context
	for _, msg := range h {
		if len(msg.Images) != 0 {
			t.Fatal("this replay requires text-only context")
		}
	}
	req := model.Request{System: record.Prompt.System, Tools: record.Prompt.Tools,
		Effort: record.Prompt.Effort, History: h}
	limits := ContextLimits{Window: record.ContextUsage.Window, MaxOutput: 64_000}
	for _, m := range slices.Backward(h) {
		if m.ContextUsage != nil {
			limits.ModelKey = m.ContextUsage.ModelKey
			break
		}
	}
	pressure, source, _ := measureContext(req, limits)
	target := compactThreshold(limits) - compactGrowthReserve(limits.Window)
	latest := latestContextInput(h)
	if latest < 0 || len(h) < 10 || target <= 0 || pressure < compactThreshold(limits) {
		t.Fatal("expected a long session above its automatic threshold")
	}
	t.Logf("messages=%d pressure=%d source=%s target=%d", len(h), pressure, source, target)
	calls, summaryInput := 0, 0
	backend := testModel{stream: func(r model.Request) (model.Result, error) {
		calls++
		if !r.AutomaticSummary || len(r.Tools) != 0 {
			t.Fatal("unexpected model request")
		}
		summaryInput = contextTokens(r)
		return model.Result{Message: model.Message{Text: strings.Repeat("测", 3000)}}, nil
	}}
	view, _, err := automaticCompact(t.Context(), backend, req, limits, pressure, false)
	if err != nil {
		t.Fatal(err)
	}
	next := req
	next.History = view
	after := contextPressure(next, limits)
	previous, kept := 0, 0
	inputs := func(history []model.Message) []string {
		var ids []string
		for _, m := range history {
			ids = append(ids, m.InputIDs...)
		}
		return ids
	}
	for _, m := range h {
		if m.Summary {
			previous++
			if slices.ContainsFunc(view, func(v model.Message) bool { return v.Summary && m.Text == v.Text }) {
				kept++
			}
		}
	}
	if !slices.Equal(inputs(h), inputs(view)) {
		t.Fatal("input ownership changed")
	}
	t.Logf("previous_summaries=%d unchanged=%d inputs=%d", previous, kept, len(inputs(view)))
	t.Logf("messages=%d projected=%d local_before=%d local_after=%d summaries=%d summary_input_estimate=%d",
		len(view), after, contextTokens(req), contextTokens(next), calls, summaryInput)
	got := latestContextInput(view)
	if after > target || calls > 1 || got < 0 {
		t.Fatal("invalid replacement or missing latest input")
	}
	wantInput, gotInput := h[latest], view[got]
	wantInput.ContextUsage, gotInput.ContextUsage = nil, nil
	if !reflect.DeepEqual(wantInput, gotInput) {
		t.Fatal("invalid replacement or missing latest input")
	}
	beforePlan, havePlan := progress.Snapshot(h)
	afterPlan, retained := progress.Snapshot(view)
	if havePlan != retained || !reflect.DeepEqual(beforePlan, afterPlan) {
		t.Fatal("checklist changed")
	}
	if historyHash(h[len(h)-8:]) != historyHash(view[len(view)-8:]) {
		t.Fatal("recent exchanges changed")
	}
}
