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
			body, err := test.wire.encode(Request{System: "instructions", Sections: []SystemSection{{Kind: "base", Source: "private-source-path"}}, History: []Message{
				{Role: "user", Text: "task", SourceText: "private-source-text", InputIDs: []string{"private-input-id"}},
				{Role: "assistant", Text: "Working.", ReplyID: "private-reply-id"},
			}}, adapterTarget{model: Model{ID: "fixture"}})
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			for _, private := range []string{"private-source-path", "private-source-text", "sourceText", "private-input-id", "inputIds", "private-reply-id", "replyId"} {
				if strings.Contains(string(raw), private) {
					t.Fatal("host identity leaked to provider", string(raw))
				}
			}
		})
	}
}
