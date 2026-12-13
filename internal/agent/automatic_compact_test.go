package agent

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gcode/internal/model"
)

func TestAutomaticCompactSpansSteeringWithoutRewritingOlderSummaries(t *testing.T) {
	for _, mode := range []string{"ordinary", "layered"} {
		t.Run(mode, func(t *testing.T) {
			checkpoint := func(goal, task string) model.Message {
				state := todoState{goalInputID: goal, Current: &TodoUpdate{Todos: []TodoItem{
					{Text: task, Status: TodoInProgress},
				}}}
				return todoMessage(state, "retained")
			}
			h := []model.Message{
				{Role: "user", UserInput: true, Text: "first", InputIDs: []string{"first"}},
				checkpoint("paused", "keep this separate"),
				{Role: "user", Text: "earlier decision", Summary: true},
				checkpoint("goal", "obsolete"),
				{Role: "user", Text: "verification record", Summary: true},
				checkpoint("goal", "current"),
				{Role: "assistant", GoalInputID: "goal", Calls: []model.Call{{ID: "a", Name: "Read"}}},
				{Role: "tool", CallID: "a", Text: strings.Repeat("before ", 3000)},
				{Role: "user", UserInput: true, GoalInputID: "goal", InputIDs: []string{"steer"}, Text: "latest instruction",
					Images: []model.Image{{MIME: "image/png", Data: "aW1n", Width: 4, Height: 4}}},
				{Role: "assistant", GoalInputID: "goal", Calls: []model.Call{{ID: "b", Name: "Read"}}},
				{Role: "tool", CallID: "b", Text: strings.Repeat("after ", 3000)},
			}
			for range 8 {
				h = append(h, model.Message{Role: "assistant", GoalInputID: "goal", Text: "recent"})
			}
			var memory *ContextMemory
			if mode == "layered" {
				memory = &ContextMemory{}
				AssignContextRefs(h)
			}
			before := model.CloneMessages(h)
			limits := ContextLimits{Window: 7000, MaxOutput: 1000}
			calls := 0
			client := testModel{stream: func(req model.Request) (model.Result, error) {
				calls++
				digest := req.History[0].Text
				left, right, ok := strings.Cut(digest, "Latest user input retained separately")
				if !ok || !strings.Contains(left, "before ") || !strings.Contains(right, "after ") ||
					strings.Contains(digest, "latest instruction") || strings.Contains(digest, "earlier decision") {
					t.Fatal("summary scope must cover both tool groups without touching protected messages")
				}
				return model.Result{Message: model.Message{Text: "new work"}}, nil
			}}
			view, next, _, err := automaticCompact(t.Context(), client, model.Request{History: h}, memory,
				limits, estimateMessages(h), false)
			if err != nil || calls != 1 || !reflect.DeepEqual(before, h) {
				t.Fatalf("unexpected fold: err=%v calls=%d", err, calls)
			}
			if len(view) != 15 || !reflect.DeepEqual(view[:3], h[:3]) || !reflect.DeepEqual(view[3], h[4]) ||
				!view[4].Summary || !strings.Contains(view[4].Text, "work after the user input") ||
				!reflect.DeepEqual(view[5], h[8]) || !isTodoCheckpoint(view[6]) {
				t.Fatal("lost earlier summaries, task ownership or steering input")
			}
			for _, goal := range []string{"goal", "paused"} {
				if !reflect.DeepEqual(todoStateForTask(view, goal), todoStateForTask(h, goal)) {
					t.Fatalf("changed checklist or reminder counters for %s", goal)
				}
			}
			if memory != nil {
				if len(next.Blocks) != 1 ||
					!reflect.DeepEqual(next.Blocks[0].Originals, slices.Concat(h[5:8], h[9:11])) {
					t.Fatal("archive must contain whole exchanges without duplicating the live instruction")
				}
			}
		})
	}
}

func TestAutomaticCompactConsolidatesFullSummaryPrefix(t *testing.T) {
	h := []model.Message{{Role: "user", Text: "first", UserInput: true}}
	state := ContextMemory{}
	for _, id := range []string{"left", "right"} {
		h = append(h, model.Message{
			Role: "user", Summary: true, Text: strings.Repeat(id, 3000), ContextRef: id,
			RetainedInputs: []string{"decision " + id}, InputIDs: []string{id},
			RetainedEvidence: []string{"verified " + id},
		})
		state.Blocks = append(state.Blocks, ContextBlock{ID: id, Tier: 1})
	}
	for range 8 {
		h = append(h, model.Message{Role: "assistant", Text: "recent"})
	}
	h = append(h, model.Message{Role: "user", UserInput: true, Text: "current"})
	AssignContextRefs(h)
	request := model.Request{History: h}
	limits := ContextLimits{Window: 5000, MaxOutput: 100}
	for _, fail := range []bool{true, false} {
		client := testModel{stream: func(req model.Request) (model.Result, error) {
			if fail {
				return model.Result{}, context.DeadlineExceeded
			}
			return model.Result{Message: model.Message{Text: "combined"}}, nil
		}}
		view, next, _, err := automaticCompact(t.Context(), client, request, &state, limits, contextTokens(request), false)
		if fail {
			if !errors.Is(err, context.DeadlineExceeded) || view != nil || !reflect.DeepEqual(next, state) {
				t.Fatal("failed consolidation replaced a previous decision with a partial excerpt")
			}
			continue
		}
		if err != nil || len(next.Blocks) != 3 || next.Blocks[2].Tier != 2 || len(ContextMemoryForView(next, view).Blocks) != 3 {
			t.Fatalf("lost nested archives: %v", err)
		}
		for _, id := range []string{"left", "right"} {
			if !slices.Contains(view[1].InputIDs, id) || !strings.Contains(view[1].Text, "decision "+id) ||
				!strings.Contains(view[1].Text, "verified "+id) {
				t.Fatal("summary omitted a protected decision or its evidence")
			}
		}
	}
}

func TestAutomaticCompactBoundsLocalCheckpointAfterTimeout(t *testing.T) {
	h := []model.Message{{Role: "user", UserInput: true, Text: "first"}}
	for _, stage := range []string{"start", "middle", "end"} {
		h = append(h, model.Message{Role: "assistant", Text: stage + strings.Repeat(" work", 4000)})
	}
	// Force the only viable fold to include all three large messages.
	for range 8 {
		h = append(h, model.Message{Role: "assistant", Text: "recent"})
	}
	h[3].Text += strings.Repeat(" tail", 12000)
	req := model.Request{History: h}
	limits := ContextLimits{Window: 28_000, MaxOutput: 1000}
	client := testModel{stream: func(model.Request) (model.Result, error) {
		return model.Result{}, context.DeadlineExceeded
	}}
	view, _, summary, err := automaticCompact(t.Context(), client, req, nil, limits, contextTokens(req), false)
	if err != nil || len(summary) > 24_000 || estimateMessages(view) >= compactThreshold(limits) {
		t.Fatalf("unbounded local summary: bytes=%d err=%v", len(summary), err)
	}
	for _, stage := range []string{"start", "middle", "end"} {
		if !strings.Contains(summary, stage) {
			t.Fatalf("missing evidence from %s", stage)
		}
	}
}

func TestRunStopsOnlyOnVerifiedExhaustedContext(t *testing.T) {
	for _, source := range []string{"provider", "estimate", "other model", "changed history", "below window"} {
		t.Run(source, func(t *testing.T) {
			h := []model.Message{{Role: "user", UserInput: true, Text: strings.Repeat("protected", 2000)}}
			for range 10 {
				h = append(h, model.Message{Role: "assistant", Text: "recent"})
			}
			req := model.Request{History: h}
			limits := ContextLimits{Window: 5000, MaxOutput: 500, ModelKey: "selected"}
			anchor := &model.ContextUsage{Known: true, InputTokens: 9000, ModelKey: limits.ModelKey,
				HistoryHash: historyHash(h), HistoryLength: len(h) - 1, PromptHash: promptHash(req)}
			h[len(h)-1].ContextUsage = anchor
			switch source {
			case "estimate":
				anchor.Estimated = true
			case "other model":
				anchor.ModelKey = "other"
			case "changed history":
				h[2].Text = "edited"
			case "below window":
				anchor.InputTokens = 4900
			}
			calls := 0
			err := Run(t.Context(), Options{
				Request: req, ContextLimits: func() ContextLimits { return limits },
				ReplaceContext: func([]model.Message) error { t.Fatal("changed protected history"); return nil },
				Record:         func(model.Message) error { return nil }, Emit: func(Event) error { return nil },
				Pending: func(bool) []model.Message { return nil },
				Model: testModel{stream: func(model.Request) (model.Result, error) {
					calls++
					return model.Result{Message: model.Message{Role: "assistant", Text: "done"}}, nil
				}},
			})
			if source == "provider" {
				if !errors.Is(err, ErrContextBudget) || calls != 0 {
					t.Fatalf("repeated oversized request: calls=%d err=%v", calls, err)
				}
			} else if err != nil || calls != 1 {
				t.Fatalf("blocked a prediction: calls=%d err=%v", calls, err)
			}
		})
	}
}
