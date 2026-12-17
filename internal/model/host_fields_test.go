package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestHostReferencesStayOffAllProviderWires(t *testing.T) {
	for _, test := range []struct {
		name string
		wire adapter
	}{
		{"chat", chatAdapter{}}, {"responses", responsesAdapter{}}, {"messages", messagesAdapter{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			body, err := test.wire.encode(Request{History: []Message{
				{Role: "user", Text: "task", GoalInputID: "private-goal-input", InputIDs: []string{"private-input-id"}},
				{Role: "assistant", Text: "Working.", GoalInputID: "private-goal-input"},
			}}, adapterTarget{model: Model{ID: "fixture"}})
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			for _, private := range []string{"private-goal-input", "goalInputId", "private-input-id", "inputIds"} {
				if strings.Contains(string(raw), private) {
					t.Fatal("host identity leaked to provider", string(raw))
				}
			}
		})
	}
}
