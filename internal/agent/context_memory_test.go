package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/model"
)

func contextMemoryHistory() []model.Message {
	history := []model.Message{
		{Role: "user", Text: "Keep the user's constraints.", UserInput: true},
		{Role: "assistant", Calls: []model.Call{{ID: "read", Name: "Read", Arguments: `{"path":"原文.go"}`}}},
		{Role: "tool", CallID: "read", Text: "精确错误：TOKEN_EXPIRED\n" + strings.Repeat("原始日志\n", 300)},
	}
	for range 22 {
		history = append(history, model.Message{Role: "assistant", Text: strings.Repeat("completed work ", 100)})
	}
	history = append(history, model.Message{Role: "user", Text: "Latest requirement.", UserInput: true})
	AssignContextRefs(history)
	return history
}

func TestContextMemoryFoldProtectsInputsAndToolPairs(t *testing.T) {
	history := contextMemoryHistory()
	for _, test := range []struct {
		name       string
		start, end int
	}{
		{"first input", 0, 3}, {"tool call split", 1, 2}, {"orphan tool result", 2, 4},
		{"recent tail", 1, len(history) - 1}, {"reversed", 3, 1}, {"unknown", -1, 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, state, err := foldContext(history, ContextMemory{}, test.start, test.end, "summary"); err == nil || len(state.Blocks) != 0 {
				t.Fatal("unsafe fold accepted", err)
			}
		})
	}
	before := model.CloneMessages(history)
	view, state, err := foldContext(history, ContextMemory{}, 1, 3, "Read found TOKEN_EXPIRED in 原文.go; no repair yet.")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(history, before) || !reflect.DeepEqual(view[2:], history[3:]) || !reflect.DeepEqual(view[0], history[0]) {
		t.Fatal("fold rewrote protected content")
	}
	if !reflect.DeepEqual(state.Blocks[0].Originals, history[1:3]) || !view[1].Summary {
		t.Fatal("original tool exchange was not retained")
	}
	protected := model.CloneMessages(history)
	protected[4].UserInput = true
	protected[len(protected)-1].UserInput = false
	if _, _, err := foldContext(protected, ContextMemory{}, 1, 5, "summary"); err == nil {
		t.Fatal("latest user input was folded")
	}
}

func TestContextMemoryArchiveRetrievalAndHierarchy(t *testing.T) {
	history := contextMemoryHistory()
	state := ContextMemory{}
	for i := range 4 {
		start, end := i+1, i+3
		var err error
		history, state, err = foldContext(history, state, start, end, "Completed stage with preserved evidence and pending work.")
		if err != nil {
			t.Fatal(err)
		}
	}
	originalRef := state.Blocks[0].Originals[1].ContextRef
	backend := testModel{stream: func(request model.Request) (model.Result, error) {
		return model.Result{Message: model.Message{Role: "assistant", Text: "Four completed stages; TOKEN_EXPIRED remains relevant."}}, nil
	}}
	merged, next, err := CompactContext(t.Context(), backend, model.Request{History: history}, state)
	if err != nil {
		t.Fatal(err)
	}
	if next.Blocks[len(next.Blocks)-1].Tier != 2 || len(next.Blocks) != 5 {
		t.Fatal("summary hierarchy was not retained")
	}
	request := model.Request{History: merged}
	tools := contextMemoryTools(&request, &next, func(view []model.Message, state ContextMemory) error {
		request.History, next = view, state
		return nil
	})
	search := tools[2]
	out, err := search.Execute(t.Context(), "", json.RawMessage(`{"query":"TOKEN_EXPIRED"}`))
	if err != nil || !strings.Contains(out.Text, originalRef) {
		t.Fatal("original not searchable", out, err)
	}
	raw, _ := json.Marshal(map[string]any{"ref": originalRef, "limit": 18})
	out, err = tools[3].Execute(t.Context(), "", raw)
	if err != nil || !strings.Contains(out.Text, "精确错误：TOKEN_EXPIRED") || strings.Contains(out.Text, strings.Repeat("原始日志", 10)) {
		t.Fatal("exact Unicode page retrieval failed", out, err)
	}
	raw, _ = json.Marshal(map[string]any{"ref": merged[1].ContextRef})
	out, err = tools[3].Execute(t.Context(), "", raw)
	if err != nil || !strings.Contains(out.Text, state.Blocks[0].ID) {
		t.Fatal("parent lost child references", out, err)
	}
	cloned := CloneContextMemory(next)
	cloned.Blocks[0].Originals[0].Calls[0].Arguments = "changed"
	if next.Blocks[0].Originals[0].Calls[0].Arguments == "changed" {
		t.Fatal("worker archive aliases original")
	}
	thirdView, third, err := foldContext(merged, next, 1, 3, "Condensed stages and subsequent completed work.")
	if err != nil || third.Blocks[len(third.Blocks)-1].Tier != 3 || thirdView[1].ContextRef == merged[1].ContextRef {
		t.Fatal("third-level merge did not retain a new reference", err)
	}
	side := ContextMemoryForView(third, []model.Message{merged[1]})
	if len(side.Blocks) != 5 {
		t.Fatal("side chat did not retain exactly its reachable block tree", len(side.Blocks))
	}
}

func TestContextMemoryToolFailedCommitDoesNotApply(t *testing.T) {
	request := model.Request{History: contextMemoryHistory()}
	state := ContextMemory{}
	before := model.CloneMessages(request.History)
	tools := contextMemoryTools(&request, &state, func([]model.Message, ContextMemory) error { return errors.New("disk full") })
	raw, _ := json.Marshal(map[string]string{"start_ref": request.History[1].ContextRef, "end_ref": request.History[2].ContextRef, "summary": "Read failed with TOKEN_EXPIRED."})
	if _, err := tools[1].Execute(t.Context(), "", raw); err == nil {
		t.Fatal("commit failure hidden")
	}
	if !reflect.DeepEqual(before, request.History) || len(state.Blocks) != 0 {
		t.Fatal("failed compression applied")
	}
	for _, args := range []string{`null`, `{} {}`, `{"unknown":true}`} {
		if _, err := tools[0].Execute(t.Context(), "", json.RawMessage(args)); err == nil {
			t.Fatal("invalid arguments accepted", args)
		}
	}
	raw, _ = json.Marshal(map[string]string{"ref": request.History[0].ContextRef})
	if out, err := tools[3].Execute(t.Context(), "", raw); err != nil || !strings.Contains(out.Text, request.History[0].Text) {
		t.Fatal("visible search references cannot be read", out, err)
	}
}

func TestRunContextMemoryIsOptInAndDurable(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "off", true: "on"}[enabled], func(t *testing.T) {
			var state *ContextMemory
			if enabled {
				state = &ContextMemory{}
			}
			commits, steps := 0, 0
			history := contextMemoryHistory()
			backend := testModel{stream: func(request model.Request) (model.Result, error) {
				steps++
				hasStatus := false
				for _, tool := range request.Tools {
					hasStatus = hasStatus || tool.Name == "ContextStatus"
				}
				if hasStatus != enabled || strings.Contains(request.System, "Session context management") != enabled {
					t.Fatal("opt-in tools/instructions incorrect")
				}
				if enabled && steps == 1 {
					raw, _ := json.Marshal(map[string]string{"start_ref": request.History[1].ContextRef, "end_ref": request.History[2].ContextRef, "summary": "Read reported TOKEN_EXPIRED; still unresolved."})
					return model.Result{Message: model.Message{Role: "assistant", Calls: []model.Call{{ID: "fold", Name: "CompressContext", Arguments: string(raw)}}}}, nil
				}
				if enabled && (!request.History[1].Summary || len(state.Blocks) != 1 || request.History[len(request.History)-1].CallID != "fold") {
					t.Fatal("folded view or tool result missing")
				}
				return model.Result{Message: model.Message{Role: "assistant", Text: "done"}}, nil
			}}
			err := Run(t.Context(), Options{Model: backend, Request: model.Request{History: history}, Memory: state,
				ReplaceMemory:  func([]model.Message, ContextMemory) error { commits++; return nil },
				ReplaceContext: func([]model.Message) error { t.Fatal("unexpected ordinary compression"); return nil },
				Record:         func(model.Message) error { return nil }, Emit: func(Event) error { return nil }, Pending: func(bool) []model.Message { return nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			if enabled && commits != 2 || !enabled && commits != 0 {
				t.Fatal("unexpected archive commits", commits)
			}
		})
	}
}

func TestCompactContextRejectsInvalidSummaryWithoutLosingArchive(t *testing.T) {
	for _, test := range []struct {
		name   string
		result model.Message
		err    error
	}{
		{"empty", model.Message{Text: "  "}, nil},
		{"too large", model.Message{Text: strings.Repeat("x", 8001)}, nil},
		{"tool call", model.Message{Text: "summary", Calls: []model.Call{{Name: "Write"}}}, nil},
		{"upstream failure", model.Message{}, errors.New("upstream failed")},
	} {
		t.Run(test.name, func(t *testing.T) {
			history := contextMemoryHistory()
			before := model.CloneMessages(history)
			calls := 0
			_, state, err := CompactContext(context.Background(), testModel{stream: func(model.Request) (model.Result, error) {
				calls++
				return model.Result{Message: test.result}, test.err
			}}, model.Request{History: history}, ContextMemory{})
			if err == nil || len(state.Blocks) != 0 || !reflect.DeepEqual(history, before) {
				t.Fatal("invalid summary changed context", err)
			}
			want := 3
			if test.err != nil || len(test.result.Calls) > 0 {
				want = 1
			}
			if calls != want {
				t.Fatalf("summary requests = %d, want %d", calls, want)
			}
		})
	}
}

func TestCompactContextCorrectsInvalidGeneratedSummary(t *testing.T) {
	for _, invalid := range []string{"  ", strings.Repeat("中", 8001), strings.Repeat("摘", 10986), strings.Repeat("large summary ", 5000)} {
		t.Run(fmt.Sprintf("runes-%d", len([]rune(invalid))), func(t *testing.T) {
			history := contextMemoryHistory()
			before := model.CloneMessages(history)
			calls := 0
			backend := testModel{stream: func(request model.Request) (model.Result, error) {
				calls++
				if calls == 1 {
					return model.Result{Message: model.Message{Role: "assistant", Text: invalid}}, nil
				}
				last := request.History[len(request.History)-1].Text
				if !strings.Contains(last, "Previous summary was rejected:") || !strings.Contains(last, "8000") {
					t.Fatal("retry missing actionable validation feedback", last)
				}
				return model.Result{Message: model.Message{Role: "assistant", Text: "Completed work; TOKEN_EXPIRED remains unresolved."}}, nil
			}}
			view, state, err := CompactContext(t.Context(), backend, model.Request{History: history}, ContextMemory{})
			if err != nil {
				t.Fatalf("invalid generated summary aborted compaction: %v", err)
			}
			if calls != 2 || len(state.Blocks) != 1 || !view[1].Summary || !reflect.DeepEqual(history, before) {
				t.Fatal("retry did not atomically fold original history", calls, len(state.Blocks))
			}
		})
	}
}

func TestRunContextMemoryAutomaticallyFoldsBeforeBudgetOverflow(t *testing.T) {
	// A parent may impose a shorter deadline than the five-minute request limit.
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	history := []model.Message{{Role: "user", Text: "Keep the first task verbatim.", UserInput: true}}
	for i := range 60 {
		history = append(history, model.Message{Role: "assistant", Text: fmt.Sprintf("stage %d\n", i) + strings.Repeat("work ", 800)})
	}
	history = append(history, model.Message{Role: "user", Text: "Keep the latest requirement.", UserInput: true})
	state := ContextMemory{}
	summaries, normal := 0, 0
	limits := ContextLimits{Window: 20000, MaxOutput: 1000}
	err := Run(ctx, Options{
		Memory: &state, Request: model.Request{History: history}, ContextLimits: func() ContextLimits { return limits },
		ReplaceMemory: func([]model.Message, ContextMemory) error { return nil },
		Record:        func(model.Message) error { return nil }, Emit: func(Event) error { return nil }, Pending: func(bool) []model.Message { return nil },
		Model: testModel{stream: func(request model.Request) (model.Result, error) {
			if request.ContextChange == "summary" {
				if len(request.Tools) != 0 {
					t.Fatal("summary advertised tools")
				}
				summaries++
				if !request.AutomaticSummary || len(request.History) != 1 || request.System != automaticSummaryInstruction {
					t.Fatal("expected one locally prepared transcript")
				}
				return model.Result{Message: model.Message{Role: "assistant", Text: "Completed stages with original evidence available."}}, nil
			}
			normal++
			if !slices.ContainsFunc(request.Tools, func(tool model.Tool) bool { return tool.Name == "CompressContext" }) {
				t.Fatal("normal request lost context tools after compaction")
			}
			if contextTokens(request) >= compactThreshold(limits) {
				t.Fatal("normal request exceeded reserved budget")
			}
			if len(request.History) != 10 || !request.History[1].Summary {
				t.Fatalf("expected first message, one summary and eight recent messages; got %d messages", len(request.History))
			}
			for i, msg := range history[len(history)-8:] {
				if request.History[2+i].Text != msg.Text {
					t.Fatal("recent message changed", i)
				}
			}
			if request.History[0].Text != history[0].Text || request.History[len(request.History)-1].Text != history[len(history)-1].Text {
				t.Fatal("protected instructions changed")
			}
			return model.Result{Message: model.Message{Role: "assistant", Text: "done"}}, nil
		}},
	})
	if err != nil || summaries != 1 || normal != 1 || len(state.Blocks) != 1 {
		t.Fatal("budget folding failed", summaries, normal, len(state.Blocks), err)
	}
}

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
			var memory ContextMemory
			var saved []model.Message
			requests, normal, writes := 0, 0, 0
			diskErr := errors.New("disk full")
			err := Run(ctx, Options{
				Memory: &memory, Request: model.Request{History: history},
				ContextLimits: func() ContextLimits { return ContextLimits{Window: 26_000, MaxOutput: 1000} },
				ReplaceMemory: func(view []model.Message, state ContextMemory) error {
					if len(state.Blocks) > 0 {
						writes++
						if fault == "save fails" {
							return diskErr
						}
						saved = model.CloneMessages(view)
					}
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
				if !errors.Is(err, wantErr) || len(memory.Blocks) != 0 || normal != 0 || writes != wantWrites {
					t.Fatalf("interrupted commit: writes=%d normal=%d err=%v", writes, normal, err)
				}
				return
			}
			if err != nil || writes != 1 || normal != 1 || len(memory.Blocks) != 1 || !strings.Contains(memory.Blocks[0].Summary, "file contents") || saved[len(saved)-1].Text != "latest" {
				t.Fatalf("local recovery: writes=%d normal=%d err=%v", writes, normal, err)
			}
			if _, source, _ := measureContext(model.Request{History: saved}, ContextLimits{}); source != "fold checkpoint plus changes" {
				t.Fatal("lost usage checkpoint", source)
			}
		})
	}
}

func TestRunContextMemoryGrowthNudge(t *testing.T) {
	state := ContextMemory{}
	history := []model.Message{{Role: "user", Text: "task", UserInput: true}}
	for range 12 {
		history = append(history, model.Message{Role: "assistant", Text: strings.Repeat("old work ", 1200)})
	}
	err := Run(t.Context(), Options{
		Memory: &state, Request: model.Request{History: history},
		ReplaceMemory: func([]model.Message, ContextMemory) error { return nil },
		Record:        func(model.Message) error { return nil }, Emit: func(Event) error { return nil }, Pending: func(bool) []model.Message { return nil },
		Model: testModel{stream: func(request model.Request) (model.Result, error) {
			if !strings.Contains(request.History[len(request.History)-1].Text, "about 50K tokens") {
				t.Fatal("growth reminder missing")
			}
			return model.Result{Message: model.Message{Role: "assistant", Text: "done"}}, nil
		}},
	})
	if err != nil || state.NextNudge < 100000 {
		t.Fatal("growth watermark not persisted", state.NextNudge, err)
	}
}

func TestWithoutContextMemoryRemovesSavedModePrompt(t *testing.T) {
	request := model.Request{System: "original" + contextMemoryInstructions, Tools: []model.Tool{
		{Name: "Read"}, {Name: "ContextStatus"}, {Name: "CompressContext"}, {Name: "SearchContext"}, {Name: "DecompressContext"},
	}}
	got := WithoutContextMemory(request)
	if got.System != "original" || len(got.Tools) != 1 || got.Tools[0].Name != "Read" || len(request.Tools) != 5 {
		t.Fatal("disabled manual compaction retained mode tools or changed the saved prompt", got)
	}
}

func TestContextMemorySplitExchangeErrorIdentifiesEndAndSafeRange(t *testing.T) {
	history := contextMemoryHistory()
	history[1].Calls = append(history[1].Calls, model.Call{ID: "second", Name: "Read", Arguments: `{}`})
	history = append(history[:3:3], append([]model.Message{{Role: "tool", CallID: "second", Text: strings.Repeat("second result ", 100)}}, history[3:]...)...)
	AssignContextRefs(history)
	request := model.Request{History: history}
	state := ContextMemory{}
	commits := 0
	tools := contextMemoryTools(&request, &state, func(view []model.Message, next ContextMemory) error {
		commits++
		request.History = view
		state = next
		return nil
	})
	args, _ := json.Marshal(map[string]string{"start_ref": history[1].ContextRef, "end_ref": history[2].ContextRef, "summary": "Both files were inspected; no changes yet."})
	_, err := tools[1].Execute(t.Context(), "", args)
	if err == nil || !strings.Contains(err.Error(), "end_ref") || !strings.Contains(err.Error(), "tool exchange") || !strings.Contains(err.Error(), history[3].ContextRef) {
		t.Fatalf("split exchange has no actionable end boundary: %v", err)
	}
	if commits != 0 || len(state.Blocks) != 0 || !reflect.DeepEqual(request.History, history) {
		t.Fatal("rejected range changed context")
	}
	out, err := tools[0].Execute(t.Context(), "", json.RawMessage(`{}`))
	if err != nil || !strings.Contains(out.Text, "Safe range:") {
		t.Fatalf("status omitted concrete safe ranges: %s %v", out.Text, err)
	}
	args, _ = json.Marshal(map[string]string{"start_ref": history[1].ContextRef, "end_ref": history[3].ContextRef, "summary": "Both files were inspected; no changes yet."})
	if _, err := tools[1].Execute(t.Context(), "", args); err != nil {
		t.Fatal("corrected complete exchange failed:", err)
	}
	if commits != 1 || len(state.Blocks) != 1 || !reflect.DeepEqual(state.Blocks[0].Originals, history[1:4]) {
		t.Fatal("corrected fold lost complete tool exchange")
	}
}

func TestContextStatusSafeRangeCrossesPageAndProtectsRecentExchange(t *testing.T) {
	history := make([]model.Message, 51)
	for i := range history {
		history[i] = model.Message{Role: "assistant", Text: strings.Repeat("historical work ", 100), ContextRef: fmt.Sprintf("m_%d", i)}
	}
	history[0].Role = "user"
	history[1].Role, history[1].UserInput = "user", true
	for _, start := range []int{38, 41} {
		history[start].Calls = []model.Call{{ID: fmt.Sprintf("a%d", start), Name: "Read"}, {ID: fmt.Sprintf("b%d", start), Name: "Read"}}
		history[start+1].Role, history[start+1].CallID = "tool", history[start].Calls[0].ID
		history[start+2].Role, history[start+2].CallID = "tool", history[start].Calls[1].ID
	}
	request := model.Request{History: history}
	state := ContextMemory{}
	tools := contextMemoryTools(&request, &state, func([]model.Message, ContextMemory) error { t.Fatal("status must not commit"); return nil })
	out, err := tools[0].Execute(t.Context(), "", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Text, `Safe range: start_ref="m_2" end_ref="m_40"`) || !strings.Contains(out.Text, "Next offset: 40") {
		t.Fatalf("pagination hid the complete safe exchange: %s", out.Text)
	}
	spans := contextFoldRanges(history)
	if len(spans) != 1 || spans[0] != (contextFoldRange{2, 41}) {
		t.Fatalf("wrong safe range: %+v", spans)
	}
	if err := contextRangeError(history, spans[0].start, spans[0].end); err != nil {
		t.Fatal("advertised unsafe range:", err)
	}
	if err := contextRangeError(history, 5, 40); err == nil || !strings.Contains(err.Error(), `end_ref="m_40"`) {
		t.Fatal("missing precise correction:", err)
	}
}

func TestContextMemoryRangeDiagnosticsAndSafeRanges(t *testing.T) {
	history := contextMemoryHistory()
	for _, test := range []struct {
		name       string
		start, end int
		want       string
	}{
		{"missing start", -1, 3, "start_ref was not found"},
		{"missing end", 1, -1, "end_ref was not found"},
		{"first message", 0, 3, "protected first message"},
		{"reversed", 3, 1, "at or after start_ref"},
		{"orphan result", 2, 4, "start_ref"},
		{"recent messages", 1, len(history) - 2, "protected recent messages"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := contextRangeError(history, test.start, test.end)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("diagnostic=%v want %q", err, test.want)
			}
		})
	}
	history[10].UserInput = true
	history[len(history)-1].UserInput = false
	spans := contextFoldRanges(history)
	if len(spans) != 2 {
		t.Fatalf("latest input must split eligible ranges: %+v", spans)
	}
	for _, span := range spans {
		if err := contextRangeError(history, span.start, span.end); err != nil {
			t.Fatal("advertised unsafe range:", err)
		}
	}
	if err := contextRangeError(history, 1, 11); err == nil || !strings.Contains(err.Error(), "latest human input") {
		t.Fatal("missing protected input diagnostic:", err)
	}
	short := model.Request{History: history[:8]}
	state := ContextMemory{}
	tools := contextMemoryTools(&short, &state, func([]model.Message, ContextMemory) error { return nil })
	out, err := tools[0].Execute(t.Context(), "", json.RawMessage(`{}`))
	if err != nil || !strings.Contains(out.Text, "No safe range is available") || strings.Contains(out.Text, "Safe range:") {
		t.Fatalf("short history advertised compression: %s %v", out.Text, err)
	}
}

func TestCompressContextPreservesTodoState(t *testing.T) {
	for _, source := range []string{"write", "checkpoint", "newer-tail", "goal-steer"} {
		t.Run(source, func(t *testing.T) {
			history := contextMemoryHistory()
			history[len(history)-1] = model.Message{Role: "user", Text: "The accepted child finished."}
			todo := todoHistory()
			todo[1].Calls[0].Arguments = `{"todos":[{"text":"unfinished work","status":"in_progress"}]}`
			history[1], history[2] = todo[1], todo[2]
			if source == "goal-steer" {
				const goal = "goal-input"
				for i := range history {
					if history[i].Role != "tool" {
						history[i].GoalInputID = goal
					}
				}
				history[0].InputIDs = []string{goal}
				history[len(history)-1] = model.Message{Role: "user", Text: "Additional requirement.", UserInput: true, InputIDs: []string{"steer"}, GoalInputID: goal}
			}
			if source == "checkpoint" {
				retained := todoMessage(todoStateFromHistory(history[:3]), "retained")
				history[1] = retained
				history[2] = model.Message{Role: "assistant", Text: strings.Repeat("old work ", 300)}
			}
			if source == "newer-tail" {
				history[12] = model.Message{Role: "assistant", Calls: []model.Call{{ID: "new-todo", Name: "TodoWrite", Arguments: `{"todos":[{"text":"new work","status":"pending"}]}`}}}
				history[13] = model.Message{Role: "tool", CallID: "new-todo", Text: "ok"}
			}
			AssignContextRefs(history)
			want := todoStateFromHistory(model.CloneMessages(history))
			if !want.reminderDue() {
				t.Fatal("fixture should require a todo reminder")
			}
			request := model.Request{History: history}
			memory := ContextMemory{}
			commits := 0
			tools := contextMemoryTools(&request, &memory, func(view []model.Message, next ContextMemory) error {
				request.History, memory = model.CloneMessages(view), next
				commits++
				return nil
			})
			raw, _ := json.Marshal(map[string]string{"start_ref": history[1].ContextRef, "end_ref": history[9].ContextRef, "summary": "Earlier implementation work is summarized."})
			if _, err := tools[1].Execute(t.Context(), "", raw); err != nil {
				t.Fatal(err)
			}
			got := todoStateFromHistory(request.History)
			if commits != 1 || !reflect.DeepEqual(got, want) || !got.reminderDue() {
				t.Fatalf("todo state changed on compression: got=%+v want=%+v", got, want)
			}
			// Folding the retained checkpoint again must preserve counters and later writes.
			folded, _, err := foldContext(request.History, memory, 1, 4, "Earlier work remains summarized.")
			if err != nil {
				t.Fatal(err)
			}
			if got := todoStateFromHistory(folded); !reflect.DeepEqual(got, want) {
				t.Fatalf("repeated compression changed todo state: got=%+v want=%+v", got, want)
			}
		})
	}
}

func TestRunTodoReminderSurvivesManualContextCompression(t *testing.T) {
	history := contextMemoryHistory()
	history[len(history)-1] = model.Message{Role: "user", Text: "The accepted child finished."}
	initial := todoHistory()
	initial[1].Calls[0].Arguments = `{"todos":[{"text":"finish implementation","status":"in_progress"}]}`
	history[1], history[2] = initial[1], initial[2]
	// Historical data adds size without advancing the assistant reminder counter.
	for i := 3; i < len(history)-1; i++ {
		history[i].Role = "user"
	}
	AssignContextRefs(history)
	memory := ContextMemory{}
	turns, reminders := 0, 0
	completed := false
	err := Run(t.Context(), Options{
		Request: model.Request{History: history}, Memory: &memory,
		Tools:         []Tool{todoWriteTool{}, noopTool{}},
		Pending:       func(bool) []model.Message { return nil },
		ReplaceMemory: func([]model.Message, ContextMemory) error { return nil },
		Record: func(message model.Message) error {
			if strings.Contains(message.Text, "has not been updated recently") {
				reminders++
			}
			return nil
		},
		Emit: func(Event) error { return nil },
		Model: testModel{stream: func(request model.Request) (model.Result, error) {
			turns++
			if turns > 16 {
				return model.Result{}, errors.New("todo reminder never arrived")
			}
			if turns == 1 {
				raw, _ := json.Marshal(map[string]string{"start_ref": history[1].ContextRef, "end_ref": history[9].ContextRef, "summary": "Earlier implementation evidence."})
				return model.Result{Message: model.Message{Role: "assistant", Calls: []model.Call{{ID: "fold-with-todos", Name: "CompressContext", Arguments: string(raw)}}}}, nil
			}
			if state := CurrentTodos(request.History, ""); state == nil || state.Todos[0].Text != "finish implementation" {
				t.Fatal("executor lost its checklist after compression")
			}
			if completed {
				return model.Result{Message: model.Message{Role: "assistant", Text: "completed"}}, nil
			}
			if reminders > 0 {
				completed = true
				return model.Result{Message: model.Message{Role: "assistant", Calls: []model.Call{writeTodos(t, "finish-todo", TodoUpdate{Todos: []TodoItem{{Text: "finish implementation", Status: TodoCompleted}}})}}}, nil
			}
			return model.Result{Message: model.Message{Role: "assistant", Calls: []model.Call{{ID: fmt.Sprintf("work-%d", turns), Name: "Noop", Arguments: "{}"}}}}, nil
		}},
	})
	if err != nil || reminders != 1 || !completed {
		t.Fatalf("reminder/update cycle failed: err=%v reminders=%d completed=%t", err, reminders, completed)
	}
}

func TestCompactingATaskBoundaryDoesNotReviveOlderTodos(t *testing.T) {
	history := contextMemoryHistory()
	todo := todoHistory()
	history[1], history[2] = todo[1], todo[2]
	history[6] = model.Message{Role: "user", UserInput: true, Text: "An independent question."}
	AssignContextRefs(history)
	// A later protected human input lets the intermediate boundary be folded.
	folded, _, err := foldContext(history, ContextMemory{}, 4, 11, "Answered a separate question.")
	if err != nil {
		t.Fatal(err)
	}
	// Inspect before the final protected input so it cannot hide a stale list.
	if got := CurrentTodos(folded[:len(folded)-1], ""); got != nil {
		t.Fatalf("folding the new input reactivated an older list: %+v", got)
	}

	summary := testModel{stream: func(model.Request) (model.Result, error) {
		return model.Result{Message: model.Message{Role: "assistant", Text: "Earlier work."}}, nil
	}}
	for _, independent := range []bool{false, true} {
		history[6].UserInput = independent
		view, err := Compact(t.Context(), summary, model.Request{History: history[:len(history)-1]}, "")
		if err != nil {
			t.Fatal(err)
		}
		if got := CurrentTodos(view, ""); independent && got != nil || !independent && (got == nil || got.Resolution == nil) {
			t.Fatalf("manual compaction lost the task boundary: independent=%t todos=%+v", independent, got)
		}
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
			h := contextMemoryHistory()
			original := model.CloneMessages(h)
			req := model.Request{History: h}
			state := ContextMemory{}
			calls := 0
			backend := testModel{stream: func(model.Request) (model.Result, error) {
				calls++
				return model.Result{Message: model.Message{Text: tc.text}}, tc.err
			}}
			view, next, _, err := automaticCompact(t.Context(), backend, req, &state, ContextLimits{Window: 11_000, MaxOutput: 1000}, contextTokens(req), false)
			if calls != 1 || err != nil || len(view) == 0 || len(next.Blocks) != 1 || !reflect.DeepEqual(h, original) {
				t.Fatalf("local fold: calls=%d archive=%d err=%v", calls, len(next.Blocks), err)
			}
			if got := estimateMessages(view); got > 8900 {
				t.Fatalf("local fold exceeds budget: %d tokens", got)
			}
			if len(next.Blocks[0].Originals) == 0 {
				t.Fatal("local fold lost archived originals")
			}
		})
	}
}

func TestAutomaticCompactionAvoidsResummarizingProtectedHistory(t *testing.T) {
	h := []model.Message{{Role: "user", UserInput: true, Text: "first"},
		{Role: "user", Summary: true, Text: strings.Repeat("saved context ", 3000), ContextRef: "b_saved"}}
	h = append(h, todoMessage(todoState{Current: &TodoUpdate{Todos: []TodoItem{{Text: "pending", Status: "pending"}}}}, "retained"))
	h = append(h, model.Message{Role: "user", UserInput: true, Text: "current"})
	for range 8 {
		h = append(h, model.Message{Role: "assistant", Text: "recent"})
	}
	req := model.Request{History: h}
	state := ContextMemory{}
	view, _, _, err := automaticCompact(t.Context(), testModel{stream: func(model.Request) (model.Result, error) {
		t.Fatal("old summary and todo were sent to the model again")
		return model.Result{}, nil
	}}, req, &state, ContextLimits{Window: 5000}, contextTokens(req), false)
	if err == nil || view != nil {
		t.Fatal("committed an unusable context")
	}
}
