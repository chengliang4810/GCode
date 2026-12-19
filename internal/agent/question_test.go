package agent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestQuestionToolRequiresAHost(t *testing.T) {
	tool := QuestionTool{}
	if spec := tool.Definition(); spec.Name != "request_user_input" || spec.Description == "" || tool.Concurrent() {
		t.Fatalf("invalid tool: %+v", spec)
	}
	_, err := tool.Execute(t.Context(), "", json.RawMessage(`{"questions":[{"question":"Where?","header":"Path"}]}`))
	if !errors.Is(err, errQuestionUnavailable) {
		t.Fatalf("missing host: %v", err)
	}
}

func TestQuestionToolValidatesAllQuestionsBeforeAsking(t *testing.T) {
	for _, test := range []struct{ name, raw string }{
		{"old contract", `{"title":"Old?","options":["A","B"]}`},
		{"empty", `{"questions":[]}`},
		{"duplicate questions", `{"questions":[{"question":"Where?","header":"Path"},{"question":" Where? ","header":"Location"}]}`},
		{"duplicate options", `{"questions":[{"question":"Pick?","header":"Pick","options":[{"label":"A","description":"A"},{"label":"A","description":"B"}]}]}`},
		{"missing options", `{"questions":[{"question":"Pick?","header":"Pick","multiSelect":true}]}`},
		{"oversized header", `{"questions":[{"question":"Pick?","header":"1234567890123","options":[{"label":"A","description":"A"},{"label":"B","description":"B"}]}]}`},
		{"unknown option", `{"questions":[{"question":"Pick?","header":"Pick","options":[{"label":"A","description":"A","extra":true},{"label":"B","description":"B"}]}]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := (QuestionTool{}).Execute(t.Context(), "", json.RawMessage(test.raw))
			if err == nil || errors.Is(err, errQuestionUnavailable) {
				t.Fatal("passed invalid input to the host")
			}
		})
	}
}

func TestQuestionToolPropagatesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := (QuestionTool{}).Execute(ctx, "", json.RawMessage(`{"questions":[{"question":"Pick?","header":"Pick","options":[{"label":"A","description":"A"},{"label":"B","description":"B"}]}]}`))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}
