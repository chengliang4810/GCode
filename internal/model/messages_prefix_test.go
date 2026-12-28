package model

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestMessageThinkingFollowsItsExactPrefix(t *testing.T) {
	gw, ep := retryGateway(t, Messages, func(w http.ResponseWriter, n int) {
		fmt.Fprintf(w, "data: "+`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"reason","signature":"signature-%d"}}`+"\n\n", n)
		fmt.Fprintf(w, "data: "+`{"type":"content_block_start","index":1,"content_block":{"type":"redacted_thinking","data":"sealed-%d"}}`+"\n\n", n)
		fmt.Fprint(w, "data: "+`{"type":"content_block_start","index":2,"content_block":{"type":"text","text":"checking"}}`+"\n\n")
		fmt.Fprintf(w, "data: "+`{"type":"content_block_start","index":3,"content_block":{"type":"tool_use","id":"call-%d","name":"read","input":{"z":9007199254740993,"a":"file"}}}`+"\n\n", n)
		fmt.Fprint(w, "data: "+`{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`+"\n\ndata: "+`{"type":"message_stop"}`+"\n\n")
	})
	ask := func(input Request) Message {
		t.Helper()
		result, err := gw.Stream(t.Context(), input, nil)
		if err != nil {
			t.Fatal(err)
		}
		return result.Message
	}
	req := Request{System: "stable system", Tools: []Tool{{Name: "read", Parameters: map[string]any{"type": "object"}}},
		History: []Message{{Role: "user", Text: "initial task", Images: []Image{{MIME: "image/png", Data: "YWJj"}}}}}
	first := ask(req)
	req.History = append(req.History, first, Message{Role: "tool", CallID: "call-1", Text: "first result"})
	second := ask(req)
	req.History = append(req.History, second, Message{Role: "tool", CallID: "call-2", Text: "second result"})
	saved, err := json.Marshal(req.History)
	if err != nil {
		t.Fatal(err)
	}
	var restored []Message
	if err := json.Unmarshal(saved, &restored); err != nil {
		t.Fatal(err)
	}
	req.History = restored
	for _, tc := range []struct {
		name          string
		first, second bool
		change        func(*Request)
	}{
		{"reloaded", true, true, func(r *Request) {
			r.History[0].Images[0].Height = 100
			r.History[0].InputIDs = []string{"local-id"}
			r.History[0].Calls = []Call{}
		}},
		{"different system", false, false, func(r *Request) { r.System = "new instructions" }},
		{"different tools", false, false, func(r *Request) { r.Tools = nil }},
		{"rewritten result", true, false, func(r *Request) { r.History[2].Text = "different tool output" }},
		{"different image", false, false, func(r *Request) { r.History[0].Images[0].Data = "eHl6" }},
		{"compacted", false, false, func(r *Request) { r.History[0] = Message{Role: "user", Text: "earlier summary", Summary: true} }},
		{"append only", true, true, func(r *Request) { r.History = append(r.History, Message{Role: "user", Text: "continue"}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			change := req
			change.History = CloneMessages(req.History)
			tc.change(&change)
			before, _ := json.Marshal(change.History)
			ask(change)
			after, _ := json.Marshal(change.History)
			if string(before) != string(after) {
				t.Fatal("modified stored history")
			}
			all := ep.requests()
			wire := all[len(all)-1]
			for i, want := range []bool{tc.first, tc.second} {
				for _, field := range []string{"signature-", "sealed-"} {
					if strings.Contains(wire, fmt.Sprintf("%s%d", field, i+1)) != want {
						t.Fatalf("wrong reuse of %s%d", field, i+1)
					}
				}
			}
			if strings.Count(wire, "checking") != 2 || strings.Count(wire, `"type":"tool_use"`) != 2 || strings.Count(wire, `"type":"tool_result"`) != 2 ||
				strings.Count(wire, `"z":9007199254740993,"a":"file"`) != 2 || strings.Contains(wire, `"prefix":`) {
				t.Fatalf("changed the public tool transcript: %s", wire)
			}
		})
	}
}

func TestMessagesCacheMarkersSkipThinkingAndParallelSiblings(t *testing.T) {
	history := []Message{{Role: "user", Text: "go"},
		{Role: "assistant", Continuation: &Continuation{scope: "p", data: json.RawMessage(`[{"type":"tool_use","name":"read","id":"1","input":{}},{"type":"tool_use","name":"read","id":"2","input":{}},{"type":"thinking","thinking":"private","signature":"signed"},{"type":"redacted_thinking","data":"hidden"}]`)}},
		{Role: "tool", CallID: "1", Text: "first"}, {Role: "tool", CallID: "2", Text: "second"},
		{Role: "user", Text: "summarize"}}
	body, err := (messagesAdapter{}).encode(Request{System: "stable", History: history, ContextChange: "summary"}, adapterTarget{scope: "p", model: Model{ID: "m"}})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(body)
	var wire struct {
		Messages []struct {
			Content []struct {
				ID     string          `json:"id"`
				ToolID string          `json:"tool_use_id"`
				Marker json.RawMessage `json:"cache_control"`
			}
		}
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	var marked []string
	for _, m := range wire.Messages {
		for _, b := range m.Content {
			if len(b.Marker) > 0 {
				marked = append(marked, b.ID+b.ToolID)
			}
		}
	}
	if len(marked) != 2 || marked[0] != "2" || marked[1] != "2" || strings.Count(string(data), `"cache_control"`) != 3 {
		t.Fatalf("unexpected cache breakpoints: %s", data)
	}
}
