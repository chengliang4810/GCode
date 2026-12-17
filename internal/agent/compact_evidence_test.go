package agent

import (
	"reflect"
	"strings"
	"testing"

	"gcode/internal/model"
)

func TestLightCompactOnlyChangesRecoverableOldOutput(t *testing.T) {
	old := model.Message{Role: "tool", CallID: "old", OutputFile: "/saved/old.txt",
		Text: "Complete output saved to: /saved/old.txt\n" + strings.Repeat("old output ", 400)}
	h := []model.Message{
		{Role: "user", Text: "previous task", UserInput: true},
		{Role: "assistant", Calls: []model.Call{{ID: "old", Name: "Bash"}}},
		old,
		{Role: "user", Text: "current task", UserInput: true},
	}
	for range 8 {
		h = append(h, model.Message{Role: "assistant", Text: "current evidence"})
	}
	req := model.Request{History: h}
	if got := planLightCompact(req, func(int) bool { return false }); got != nil || h[2].Text != old.Text {
		t.Fatal("insufficient plan modified the original")
	}
	got := planLightCompact(req, func(tokens int) bool { return tokens < contextTokens(req)-1500 })
	if len(got) != len(h) || got[2].CallID != old.CallID || !strings.Contains(got[2].Text, old.OutputFile) ||
		h[2].Text != old.Text || !reflect.DeepEqual(got[3:], h[3:]) {
		t.Fatal("light compaction broke the tool pair, output reference or current task")
	}
}

func TestRunLightCompactSkipsSummary(t *testing.T) {
	old := model.Message{Role: "tool", CallID: "old", OutputFile: "/saved/result",
		Text: "Complete output saved to: /saved/result\n" + strings.Repeat("archived output ", 1_000)}
	history := []model.Message{
		{Role: "user", Text: "old task", UserInput: true},
		{Role: "assistant", Calls: []model.Call{{ID: "old", Name: "Bash"}}},
		old, {Role: "user", Text: "new task", UserInput: true},
	}
	for range 8 {
		history = append(history, model.Message{Role: "assistant", Text: "current task evidence"})
	}
	writes, requests := 0, 0
	save := func(view []model.Message) error {
		writes++
		if len(view) != len(history) || view[2].Text == old.Text || !strings.Contains(view[2].Text, old.OutputFile) {
			t.Fatal("saved an unexpected context projection")
		}
		return nil
	}
	err := Run(t.Context(), Options{
		Request: model.Request{History: history}, ContextLimits: func() ContextLimits { return ContextLimits{Window: 7_000} },
		Record: func(model.Message) error { return nil }, Emit: func(Event) error { return nil },
		Pending: func(bool) []model.Message { return nil }, ReplaceContext: save,
		Model: testModel{stream: func(req model.Request) (model.Result, error) {
			requests++
			if req.ContextChange != "compacted" || writes != 1 || req.History[2].Text == old.Text {
				t.Fatal("expected one saved light projection before the normal request")
			}
			return model.Result{Message: model.Message{Role: "assistant", Text: "Done."}}, nil
		}},
	})
	if err != nil || writes != 1 || requests != 1 {
		t.Fatalf("light compaction: writes=%d requests=%d err=%v", writes, requests, err)
	}
}
