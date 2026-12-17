package agent

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gcode/internal/model"
)

func TestAutomaticCompactSpansSteeringWithoutRewritingOlderSummaries(t *testing.T) {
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
	view, _, err := automaticCompact(t.Context(), client, model.Request{History: h},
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
}

func TestAutomaticCompactConsolidatesPriorSummaries(t *testing.T) {
	h := []model.Message{{Role: "user", Text: "first", UserInput: true}}
	for _, id := range []string{"left", "right"} {
		h = append(h, model.Message{
			Role: "user", Summary: true, Text: strings.Repeat(id, 3000),
			RetainedInputs: []string{"decision " + id}, InputIDs: []string{id},
			RetainedEvidence: []string{"verified " + id},
		})
	}
	for range 8 {
		h = append(h, model.Message{Role: "assistant", Text: "recent"})
	}
	h = append(h, model.Message{Role: "user", UserInput: true, Text: "current"})
	request := model.Request{History: h}
	client := testModel{stream: func(model.Request) (model.Result, error) {
		return model.Result{Message: model.Message{Text: "combined"}}, nil
	}}
	view, summary, err := automaticCompact(t.Context(), client, request, ContextLimits{Window: 5000, MaxOutput: 100}, contextTokens(request), false)
	if err != nil || summary != "combined" || !view[1].Summary || !strings.Contains(view[1].Text, "combined") ||
		view[len(view)-1].Text != "current" {
		t.Fatalf("consolidation lost prior summaries or the current input: %v", err)
	}
	for _, id := range []string{"left", "right"} {
		if !slices.Contains(view[1].InputIDs, id) || !strings.Contains(view[1].Text, "decision "+id) ||
			!strings.Contains(view[1].Text, "verified "+id) {
			t.Fatal("summary omitted a protected decision or its evidence")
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
	view, summary, err := automaticCompact(t.Context(), client, req, limits, contextTokens(req), false)
	if err != nil || len(summary) > 24_000 || estimateMessages(view) >= compactThreshold(limits) {
		t.Fatalf("unbounded local summary: bytes=%d err=%v", len(summary), err)
	}
	for _, stage := range []string{"start", "middle", "end"} {
		if !strings.Contains(summary, stage) {
			t.Fatalf("missing evidence from %s", stage)
		}
	}
}

func compactionFixtureHistory() []model.Message {
	history := []model.Message{
		{Role: "user", Text: "Keep the user's constraints.", UserInput: true},
		{Role: "assistant", Calls: []model.Call{{ID: "read", Name: "Read", Arguments: `{"path":"原文.go"}`}}},
		{Role: "tool", CallID: "read", Text: "精确错误：TOKEN_EXPIRED\n" + strings.Repeat("原始日志\n", 300)},
	}
	for range 22 {
		history = append(history, model.Message{Role: "assistant", Text: strings.Repeat("completed work ", 100)})
	}
	history = append(history, model.Message{Role: "user", Text: "Latest requirement.", UserInput: true})
	return history
}

// A failed or cancelled summary must not commit a partial projection. A usable
// local excerpt is saved once, so the next normal request already sees it.
func TestAutomaticCompactionCommitsUsableLocalResultOnly(t *testing.T) {
	for _, fault := range []string{"timeout", "oversized", "tool call", "cancel", "save fails"} {
		t.Run(fault, func(t *testing.T) {
			history := []model.Message{{Role: "user", Text: "first", UserInput: true}}
			for i := range 30 {
				id := fmt.Sprint(i)
				history = append(history, model.Message{Role: "assistant", Calls: []model.Call{{ID: id, Name: "Read"}}},
					model.Message{Role: "tool", CallID: id, Text: strings.Repeat("file contents ", 250)})
			}
			history = append(history, model.Message{Role: "user", Text: "latest", UserInput: true})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var saved []model.Message
			requests, normal, writes := 0, 0, 0
			diskErr := errors.New("disk full")
			err := Run(ctx, Options{
				Request:       model.Request{History: history},
				ContextLimits: func() ContextLimits { return ContextLimits{Window: 26_000, MaxOutput: 1000} },
				ReplaceContext: func(view []model.Message) error {
					writes++
					if fault == "save fails" {
						return diskErr
					}
					saved = model.CloneMessages(view)
					return nil
				},
				Record: func(model.Message) error { return nil }, Emit: func(Event) error { return nil },
				Pending: func(bool) []model.Message { return nil },
				Model: testModel{stream: func(request model.Request) (model.Result, error) {
					if request.ContextChange != "summary" {
						normal++
						return model.Result{Message: model.Message{Role: "assistant", Text: "done"}}, nil
					}
					requests++
					switch fault {
					case "cancel":
						cancel()
					case "oversized":
						return model.Result{Message: model.Message{Text: strings.Repeat("x", 8001)}}, nil
					case "tool call":
						return model.Result{Message: model.Message{Calls: []model.Call{{Name: "Write"}}}}, nil
					}
					return model.Result{}, context.DeadlineExceeded
				}},
			})
			if requests != 1 {
				t.Fatalf("summary requests = %d", requests)
			}
			if fault == "cancel" || fault == "save fails" {
				wantErr, wantWrites := error(context.Canceled), 0
				if fault == "save fails" {
					wantErr, wantWrites = diskErr, 1
				}
				if !errors.Is(err, wantErr) || normal != 0 || writes != wantWrites {
					t.Fatalf("interrupted commit: writes=%d normal=%d err=%v", writes, normal, err)
				}
				return
			}
			summarized := slices.ContainsFunc(saved, func(m model.Message) bool {
				return m.Summary && strings.Contains(m.Text, "file contents")
			})
			if err != nil || writes != 1 || normal != 1 || !summarized || saved[len(saved)-1].Text != "latest" {
				t.Fatalf("local recovery: writes=%d normal=%d err=%v", writes, normal, err)
			}
			if _, source, _ := measureContext(model.Request{History: saved}, ContextLimits{}); source != "fold checkpoint plus changes" {
				t.Fatal("lost usage checkpoint", source)
			}
		})
	}
}

func TestAutomaticCompactionFitsLocalFallback(t *testing.T) {
	for _, tc := range []struct {
		name string
		text string
		err  error
	}{
		{name: "summary timeout", err: context.DeadlineExceeded},
		{name: "summary exceeds budget", text: strings.Repeat("界", 8000)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := compactionFixtureHistory()
			original := model.CloneMessages(h)
			req := model.Request{History: h}
			calls := 0
			backend := testModel{stream: func(model.Request) (model.Result, error) {
				calls++
				return model.Result{Message: model.Message{Text: tc.text}}, tc.err
			}}
			view, summary, err := automaticCompact(t.Context(), backend, req,
				ContextLimits{Window: 11_000, MaxOutput: 1000}, contextTokens(req), false)
			if calls != 1 || err != nil || len(view) == 0 || summary == "" || !reflect.DeepEqual(h, original) {
				t.Fatalf("local fold: calls=%d summary_bytes=%d err=%v", calls, len(summary), err)
			}
			if got := estimateMessages(view); got > 8900 {
				t.Fatalf("local fold exceeds budget: %d tokens", got)
			}
		})
	}
}

func TestAutomaticCompactionAvoidsResummarizingProtectedHistory(t *testing.T) {
	h := []model.Message{{Role: "user", UserInput: true, Text: "first"},
		{Role: "user", Summary: true, Text: strings.Repeat("saved context ", 3000)}}
	h = append(h, todoMessage(todoState{Current: &TodoUpdate{Todos: []TodoItem{{Text: "pending", Status: "pending"}}}}, "retained"))
	h = append(h, model.Message{Role: "user", UserInput: true, Text: "current"})
	for range 8 {
		h = append(h, model.Message{Role: "assistant", Text: "recent"})
	}
	req := model.Request{History: h}
	view, _, err := automaticCompact(t.Context(), testModel{stream: func(model.Request) (model.Result, error) {
		t.Fatal("old summary and todo were sent to the model again")
		return model.Result{}, nil
	}}, req, ContextLimits{Window: 5000}, contextTokens(req), false)
	if err == nil || view != nil {
		t.Fatal("committed an unusable context")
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
