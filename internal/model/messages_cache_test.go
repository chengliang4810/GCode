package model

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestMessagesCompactionKeepsBothSystemBreakpoints(t *testing.T) {
	const global = "global rules"
	const project = "project instructions\n\nlocal skills"
	const stable = global + "\n\n" + project
	r := Request{
		System: stable + "\n\nactive goal",
		Sections: []SystemSection{
			{Kind: "base"},
			{Kind: "project", Start: len(global) + 2},
			{Kind: "skills", Start: len(stable) - len("local skills")},
			{Kind: "goal", Dynamic: true, Start: len(stable) + 2},
		},
		History: []Message{{Role: "user", Text: "original"}, {Role: "assistant", Text: "reply"}, {Role: "user", Text: "continue"}},
	}
	var baseline any
	for _, change := range []string{"", "summary", "compacted"} {
		r.ContextChange = change
		switch change {
		case "summary":
			r.History = append(r.History, Message{Role: "user", Text: "temporary instruction"})
		case "compacted":
			r.History = []Message{{Role: "user", Summary: true, Text: "digest"}, {Role: "assistant", Text: "reply"}, {Role: "user", Text: "continue"}}
		}
		for _, skip := range []bool{false, true} {
			body, err := (messagesAdapter{}).encode(r, adapterTarget{model: Model{ID: "m"}, skipCache: skip})
			if err != nil {
				t.Fatal(err)
			}
			wire, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			n := strings.Count(string(wire), `"cache_control"`)
			if skip {
				if n != 0 {
					t.Fatal("cache opt-out ignored")
				}
				continue
			}
			blocks := body["system"].([]any)
			if n != 4 || len(blocks) != 3 {
				t.Fatalf("%s: markers=%d blocks=%d", change, n, len(blocks))
			}
			for i, want := range []string{global, project, "active goal"} {
				block := blocks[i].(map[string]any)
				if block["text"] != want || (block["cache_control"] != nil) != (i < 2) {
					t.Fatalf("%s block %d: %v", change, i, block)
				}
			}
			if baseline != nil && !reflect.DeepEqual(baseline, blocks) {
				t.Fatal("system changed across compression")
			}
			baseline = blocks
		}
	}
}

func TestMessagesCacheBreakpointFollowsConversationAndPrecedesSummary(t *testing.T) {
	target := adapterTarget{model: Model{ID: "m"}}
	history := []Message{{Role: "user", Text: "task"}, {Role: "assistant", Calls: []Call{{ID: "r", Name: "Read", Arguments: "{}"}}},
		{Role: "tool", CallID: "r", Text: "content"}}
	for _, summary := range []bool{false, true} {
		name := "conversation"
		request := Request{System: "stable", History: CloneMessages(history)}
		if summary {
			name = "summary"
			request.ContextChange = "summary"
			request.History = append(request.History, Message{Role: "user", Text: "summarize"})
		}
		t.Run(name, func(t *testing.T) {
			body, err := (messagesAdapter{}).encode(request, target)
			if err != nil {
				t.Fatal(err)
			}
			messages := body["messages"].([]any)
			marked := 0
			for i, message := range messages {
				content := message.(map[string]any)["content"].([]any)
				for j, block := range content {
					hasMarker := block.(map[string]any)["cache_control"] != nil
					if hasMarker != (i >= 1 && j == 0) {
						t.Fatalf("unexpected cache marker at %d/%d: %v", i, j, block)
					}
					if hasMarker {
						marked++
					}
				}
			}
			if marked != 2 || !reflect.DeepEqual(history, request.History[:len(history)]) {
				t.Fatal("cache annotation changed source history")
			}
		})
	}
}

func TestDiagnosticMessageHashesIgnoreMovingCacheMarkersOnly(t *testing.T) {
	// The assistant turn keeps the roles alternating, so the appended user
	// message stays a separate message and only the cache marker moves.
	first := Request{History: []Message{{Role: "user", Text: "first"}, {Role: "assistant", Text: "answer"}}}
	payload, _ := (messagesAdapter{}).encode(first, adapterTarget{model: Model{ID: "m"}})
	body, _ := json.Marshal(payload)
	before := requestDiagnostics(payload, body, first)
	second := first
	second.History = append(CloneMessages(first.History), Message{Role: "user", Text: "second"})
	payload, _ = (messagesAdapter{}).encode(second, adapterTarget{model: Model{ID: "m"}})
	body, _ = json.Marshal(payload)
	after := requestDiagnostics(payload, body, second)
	if before.SHA256 == after.SHA256 || before.MessageHashes[0] != after.MessageHashes[0] {
		t.Fatal("moving a cache marker was confused with rewriting history")
	}
}

func TestDiagnosticCacheMarkerNormalizationPreservesToolInput(t *testing.T) {
	block := map[string]any{"type": "tool_use", "cache_control": map[string]any{"type": "ephemeral"},
		"input": map[string]any{"cache_control": "business-data", "number": json.RawMessage("9007199254740993")}}
	message := map[string]any{"role": "assistant", "content": []any{block}}
	first := diagnosticValueHash(withoutCacheMarkers(message))
	block["cache_control"] = map[string]any{"type": "ephemeral", "ttl": "1h"}
	if first != diagnosticValueHash(withoutCacheMarkers(message)) {
		t.Fatal("marker metadata affected content comparison")
	}
	block["input"].(map[string]any)["cache_control"] = "changed business data"
	if first == diagnosticValueHash(withoutCacheMarkers(message)) {
		t.Fatal("normalization hid a changed tool argument")
	}
}

func TestMessagesCacheAnnotationPreservesOpaqueIntegerArguments(t *testing.T) {
	original := json.RawMessage(`[{"type":"tool_use","id":"c","name":"Read","input":{"number":9007199254740993}}]`)
	request := Request{History: []Message{{Role: "assistant", Continuation: &Continuation{scope: "same", data: original}}}}
	body, err := (messagesAdapter{}).encode(request, adapterTarget{model: Model{ID: "m"}, scope: "same"})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(body)
	if !strings.Contains(string(encoded), "9007199254740993") || string(request.History[0].Continuation.data) != string(original) {
		t.Fatal("cache annotation rounded or mutated opaque continuation")
	}
}
