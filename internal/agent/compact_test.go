package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"gcode/internal/model"
)

type slowSummaryModel struct{}

func (slowSummaryModel) Stream(ctx context.Context, _ model.Request, _ func(model.Delta) error) (model.Result, error) {
	timer := time.NewTimer(4 * time.Minute)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return model.Result{}, ctx.Err()
	case <-timer.C:
		return model.Result{Message: model.Message{Text: "complete summary"}}, nil
	}
}

func TestContextSummaryCanFinishWithinModelRequestTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		result, err := streamContextSummary(t.Context(), slowSummaryModel{}, model.Request{})
		if err != nil || result.Message.Text != "complete summary" {
			t.Fatalf("summary did not finish: %v", err)
		}
	})
}

func TestCompactionReusesOriginalRequestPrefixAndRejectsToolExecution(t *testing.T) {
	history := []model.Message{
		{Role: "user", Text: "inspect", UserInput: true},
		{Role: "assistant", Calls: []model.Call{{ID: "read", Name: "Read", Arguments: "{}"}}},
		{Role: "tool", CallID: "read", Text: "original output"},
		{Role: "user", Text: "continue"}, {Role: "assistant", Text: "working"}, {Role: "user", Text: "finish"},
	}
	for range 5 {
		history = append(history, model.Message{Role: "user", Text: "follow-up"})
	}
	request := model.Request{System: "stable system", Effort: "high", Tools: []model.Tool{{Name: "Read"}}, History: history}
	for _, calls := range []bool{false, true} {
		name := "summary"
		if calls {
			name = "tool request rejected"
		}
		t.Run(name, func(t *testing.T) {
			backend := testModel{stream: func(got model.Request) (model.Result, error) {
				if len(got.Tools) != 0 {
					t.Fatal("summary advertised tools")
				}
				if got.System != request.System || got.Effort != request.Effort ||
					!reflect.DeepEqual(got.History[:3], request.History[:3]) || got.ContextChange != "summary" {
					t.Fatalf("summary rewrote cached prefix: %+v", got)
				}
				last := got.History[len(got.History)-1]
				if !strings.Contains(last.Text, "do not call tools") {
					t.Fatal("summary has no no-tools instruction")
				}
				result := model.Result{Message: model.Message{Role: "assistant", Text: "summary"}}
				if calls {
					result.Message.Calls = []model.Call{{ID: "unsafe", Name: "Write"}}
				}
				return result, nil
			}}
			got, err := Compact(t.Context(), backend, request, "")
			if calls {
				if err == nil || got != nil {
					t.Fatal("summary accepted tool execution")
				}
			} else if err != nil || !got[0].Summary || !reflect.DeepEqual(got[1], history[0]) || !reflect.DeepEqual(got[2:], history[3:]) {
				t.Fatalf("summary failed or changed retained tail: %v, %+v", err, got)
			}
		})
	}
}

func TestOrdinaryCompactionReplacesLongHistoryWithOneSummary(t *testing.T) {
	const objective = "Check the sending flow and preserve its evidence"
	latest := model.Message{Role: "user", UserInput: true, Text: "Now check the transport", InputIDs: []string{"latest"},
		Images: []model.Image{attachmentImage(t, 3, 2)}}
	history := []model.Message{{Role: "user", UserInput: true, Text: objective, InputIDs: []string{"objective"}}}
	for i := range 1400 {
		if i == 700 {
			history = append(history, latest)
		}
		callID := fmt.Sprint(i)
		history = append(history,
			model.Message{Role: "assistant", Calls: []model.Call{{ID: callID, Name: "Read", Arguments: "{}"}}, Reasoning: "hidden reasoning"},
			model.Message{Role: "tool", CallID: callID, Text: strings.Repeat("historical evidence ", 120)},
		)
	}
	history = append(history, model.Message{Role: "assistant", Text: "Late historical finding: the host received the command."})
	for i := range 8 {
		history = append(history, model.Message{Role: "assistant", Text: fmt.Sprintf("Protected recent message %d", i)})
	}
	original := model.CloneMessages(history)
	tail := original[len(original)-8:]
	request := model.Request{History: history}
	backend := testModel{stream: func(got model.Request) (model.Result, error) {
		if got.ContextChange != "summary" || len(got.History) != 2 || len(got.Tools) != 0 {
			t.Fatal("long history did not become one bounded summary request")
		}
		source := got.History[0]
		wire, _ := json.Marshal(source.Text)
		if len(wire) > summaryHistoryBytes || len(source.Images) != 0 ||
			!strings.Contains(source.Text, objective) || !strings.Contains(source.Text, latest.Text) ||
			!strings.Contains(source.Text, "the host received the command") || strings.Contains(source.Text, "hidden reasoning") ||
			!strings.Contains(source.Text, "tool Read: Arguments: {}") {
			t.Fatal("summary material lost task evidence or exceeded its bound")
		}
		return model.Result{Message: model.Message{Role: "assistant", Text: "Completed historical checks."}}, nil
	}}
	view, err := Compact(t.Context(), backend, request, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(view) != 10 || !view[0].Summary || !strings.Contains(view[0].Text, objective) ||
		!reflect.DeepEqual(view[1], latest) || !reflect.DeepEqual(view[2:], tail) {
		t.Fatalf("compaction lost the original request or protected tail (messages=%d)", len(view))
	}
	if !reflect.DeepEqual(history, original) {
		t.Fatal("compaction modified original history")
	}
}

func TestOrdinaryCompactionPreservesSeparateGoalAndTaskTodos(t *testing.T) {
	const goalID = "goal-input"
	history := []model.Message{
		{Role: "user", UserInput: true, GoalInputID: goalID, InputIDs: []string{goalID}, Text: "Ship the app"},
		{Role: "assistant", GoalInputID: goalID, Calls: []model.Call{{
			ID: "goal-todo", Name: "TodoWrite", Arguments: `{"todos":[{"text":"Verify deployment","status":"pending"}]}`,
		}}},
		{Role: "tool", CallID: "goal-todo", Text: "[ ] Verify deployment"},
		{Role: "user", UserInput: true, Text: "Check a separate issue"},
		{Role: "assistant", Calls: []model.Call{{
			ID: "task-todo", Name: "TodoWrite", Arguments: `{"todos":[{"text":"Inspect logs","status":"in_progress"}]}`,
		}}},
		{Role: "tool", CallID: "task-todo", Text: "[~] Inspect logs"},
	}
	for range 8 {
		history = append(history, model.Message{Role: "assistant", Text: "Current task progress"})
	}
	backend := testModel{stream: func(model.Request) (model.Result, error) {
		return model.Result{Message: model.Message{Role: "assistant", Text: "Earlier progress."}}, nil
	}}
	view, err := Compact(t.Context(), backend, model.Request{History: history}, goalID)
	if err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{goalID, ""} {
		if want, got := CurrentTodos(history, owner), CurrentTodos(view, owner); want == nil || !reflect.DeepEqual(want, got) {
			t.Fatalf("todo state for %q after compaction = %+v, want %+v", owner, got, want)
		}
	}
}

func TestRunKeepsOldToolResultsUnchangedBelowContextPressure(t *testing.T) {
	history := []model.Message{
		{Role: "user", Text: "first", UserInput: true},
		{Role: "assistant", Calls: []model.Call{{ID: "old", Name: "Read"}}},
		{Role: "tool", CallID: "old", Text: strings.Repeat("old output\n", 1000)},
		{Role: "user", Text: "second", UserInput: true},
		{Role: "assistant", Text: "done"},
		{Role: "user", Text: "third", UserInput: true},
	}
	err := Run(t.Context(), Options{
		Model: testModel{stream: func(request model.Request) (model.Result, error) {
			if !reflect.DeepEqual(request.History, history) {
				t.Fatal("historical prefix was rewritten without context pressure")
			}
			return model.Result{Message: model.Message{Role: "assistant", Text: "done"}}, nil
		}},
		ContextLimits:  func() ContextLimits { return ContextLimits{Window: 1_000_000} },
		Request:        model.Request{History: history},
		ReplaceContext: func([]model.Message) error { t.Fatal("unexpected compaction"); return nil },
		Record:         func(model.Message) error { return nil }, Emit: func(Event) error { return nil }, Pending: func(bool) []model.Message { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
}
func TestCompactionUsesUpdatedContextWindowBetweenSteps(t *testing.T) {
	window, normal, summaries, replacements := 0, 0, 0, 0
	var history []model.Message
	for range 24 {
		history = append(history, model.Message{Role: "user", Text: strings.Repeat("history ", 100), UserInput: true})
	}
	backend := testModel{stream: func(request model.Request) (model.Result, error) {
		if request.ContextChange == "summary" {
			summaries++
			return model.Result{Message: model.Message{Role: "assistant", Text: "Earlier task context."}, Stop: model.StopComplete}, nil
		}
		normal++
		if normal == 1 {
			// Lower the live capacity enough to trigger compaction while
			// still allowing the protected tail and tool definitions to fit.
			window = contextTokens(request) - 1000
			return model.Result{Message: model.Message{Role: "assistant", Calls: []model.Call{{
				ID: "write", Name: "Write", Arguments: `{"file_path":"proof.txt","content":"done"}`,
			}}}, Stop: model.StopTools}, nil
		}
		return model.Result{Message: model.Message{Role: "assistant", Text: "Done."}, Stop: model.StopComplete}, nil
	}}
	err := Run(t.Context(), Options{
		Model: backend, ContextLimits: func() ContextLimits { return ContextLimits{Window: window} },
		CWD: t.TempDir(), Tools: CoreTools(), Request: model.Request{History: history},
		ReplaceContext: func([]model.Message) error { replacements++; return nil },
		Record:         func(model.Message) error { return nil },
		Emit:           func(Event) error { return nil },
		Pending:        func(bool) []model.Message { return nil },
	})
	if err != nil || normal != 2 || summaries != 1 || replacements != 1 {
		t.Fatalf("updated capacity was not applied: normal=%d summaries=%d replacements=%d err=%v", normal, summaries, replacements, err)
	}
}

func TestCompactionPreservesQueuedInputOwnership(t *testing.T) {
	history := make([]model.Message, 20)
	for i := range history {
		history[i] = model.Message{Role: "user", Text: "requirement", InputIDs: []string{fmt.Sprint(i)}}
	}
	result, err := Compact(context.Background(), &imagePressureModel{}, model.Request{History: history}, "")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, message := range result {
		ids = append(ids, message.InputIDs...)
	}
	var want []string
	for _, message := range history {
		want = append(want, message.InputIDs...)
	}
	if !slices.Equal(ids, want) {
		t.Fatalf("compaction lost input ownership: %v, want %v", ids, want)
	}
	cloned := model.CloneMessages(result)
	cloned[0].InputIDs[0] = "changed"
	if result[0].InputIDs[0] != "0" {
		t.Fatal("worker history shares input ownership metadata")
	}
}

type imagePressureModel struct {
	called bool
}

func (m *imagePressureModel) Stream(_ context.Context, request model.Request, _ func(model.Delta) error) (model.Result, error) {
	m.called = true
	return model.Result{
		Message: model.Message{Role: "assistant", Text: "image received"}, Stop: model.StopComplete,
	}, nil
}

func TestFirstImageRequestDoesNotFailTryingToCompactTooLittleHistory(t *testing.T) {
	bound := &imagePressureModel{}
	err := Run(context.Background(), Options{
		Model: bound, ContextLimits: func() ContextLimits { return ContextLimits{Window: 8192} },
		Request: model.Request{History: []model.Message{{
			Role: "user", Text: "inspect", Images: []model.Image{{MIME: "image/png", Width: 2048, Height: 2048}},
		}}},
		ReplaceContext: func([]model.Message) error {
			t.Fatal("an initial image cannot produce a complete prefix for compaction")
			return nil
		},
		Record:  func(model.Message) error { return nil },
		Emit:    func(Event) error { return nil },
		Pending: func(bool) []model.Message { return nil },
	})
	if err != nil || !bound.called {
		t.Fatalf("image request failed before reaching the model: %v", err)
	}
}
