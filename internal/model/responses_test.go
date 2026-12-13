package model

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestResponsesInstructionsLeadReplayableHistory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		system     string
		wantSystem string
	}{
		{name: "instructions", system: "stable rules" + SystemPromptDynamicBoundary + "context", wantSystem: "stable rules\n\ncontext"},
		{name: "empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := json.RawMessage(`[{"type":"function_call","call_id":"call-1","name":"Read","arguments":"{}"}]`)
			request := Request{System: tc.system, History: []Message{
				{Role: "user", Text: "inspect"},
				{Role: "assistant", Continuation: &Continuation{scope: "target", data: raw}},
				{Role: "tool", CallID: "call-1", Text: "file contents"},
			}}
			payload, err := (responsesAdapter{}).encode(request, adapterTarget{scope: "target", model: Model{ID: "custom-model"}})
			if err != nil {
				t.Fatal(err)
			}
			if _, exists := payload["instructions"]; exists {
				t.Fatal("instructions must travel in input")
			}
			items := payload["input"].([]any)
			offset := 0
			if tc.wantSystem != "" {
				offset = 1
				if !reflect.DeepEqual(items[0], map[string]any{"role": "developer", "content": tc.wantSystem}) {
					t.Fatalf("first message = %#v", items[0])
				}
			}
			if len(items) != 3+offset {
				t.Fatalf("input length = %d", len(items))
			}
			if items[offset].(map[string]any)["role"] != "user" ||
				string(items[offset+1].(json.RawMessage)) != `{"type":"function_call","call_id":"call-1","name":"Read","arguments":"{}"}` ||
				items[offset+2].(map[string]any)["call_id"] != "call-1" {
				t.Fatalf("history order or replay changed: %#v", items)
			}
		})
	}
}

func TestResponsesUsageDoesNotAddCachedTokens(t *testing.T) {
	t.Parallel()
	fixture := `data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":100,"output_tokens":7,"input_tokens_details":{"cached_tokens":70}}}}` + "\n\n"
	result, err := decodeStream(strings.NewReader(fixture), responsesAdapter{}.decoder(), nil)
	want := Usage{Known: true, OutputKnown: true, CacheKnown: true, Input: 100, Output: 7, Cached: 70}
	if err != nil || result.Usage != want {
		t.Fatalf("usage = %+v, error = %v; want %+v", result.Usage, err, want)
	}
}

func TestResponsesPlaceholderUsageDoesNotMakeUsageKnown(t *testing.T) {
	t.Parallel()
	fixture := `data: {"type":"response.created","response":{"usage":{"input_tokens":0,"output_tokens":0}}}` + "\n\n" +
		"data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n"
	result, err := decodeStream(strings.NewReader(fixture), responsesAdapter{}.decoder(), nil)
	if err != nil || result.Usage != (Usage{}) {
		t.Fatalf("placeholder usage became final usage: %+v %v", result.Usage, err)
	}
}

func TestResponsesKeepsToolCallsThatOnlyArriveAsDeltas(t *testing.T) {
	t.Parallel()
	// A compatible endpoint streams the tool arguments and never repeats the
	// call in the final output array. The call must still execute.
	fixture := `data: {"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","call_id":"call-1","name":"Read"}}` + "\n\n" +
		`data: {"type":"response.function_call_arguments.delta","output_index":0,"delta":"{\"path\":"}` + "\n\n" +
		`data: {"type":"response.function_call_arguments.delta","output_index":0,"delta":"\"a.txt\"}"}` + "\n\n" +
		`data: {"type":"response.completed","response":{"status":"completed"}}` + "\n\n"
	result, err := decodeStream(strings.NewReader(fixture), responsesAdapter{}.decoder(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Message.Calls) != 1 {
		t.Fatalf("streamed tool call was dropped: %+v", result)
	}
	call := result.Message.Calls[0]
	if call.ID != "call-1" || call.Name != "Read" || call.Arguments != `{"path":"a.txt"}` {
		t.Fatalf("streamed tool call changed: %+v", call)
	}
	if result.Message.Continuation == nil || !strings.Contains(string(result.Message.Continuation.data), "function_call") {
		t.Fatalf("streamed tool call is missing from the replayed output: %+v", result.Message.Continuation)
	}
}

func TestResponsesReportsStreamedToolArgumentsWithoutACall(t *testing.T) {
	t.Parallel()
	fixture := `data: {"type":"response.function_call_arguments.delta","output_index":0,"delta":"{}"}` + "\n\n" +
		`data: {"type":"response.completed","response":{"status":"completed"}}` + "\n\n"
	if _, err := decodeStream(strings.NewReader(fixture), responsesAdapter{}.decoder(), nil); err == nil {
		t.Fatal("streamed tool arguments without a call were reported as a complete answer")
	}
}

func TestResponsesStreamedToolIdentity(t *testing.T) {
	const first = `data: {"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"item-a","call_id":"call-a","name":"Read"}}` + "\n\n"
	const second = `data: {"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","id":"item-b","call_id":"call-b","name":"Read"}}` + "\n\n"
	const stop = `data: {"type":"response.completed","response":{"status":"completed"}}` + "\n\n"
	t.Run("item id is distinct from call id", func(t *testing.T) {
		fixture := first + second +
			`data: {"type":"response.function_call_arguments.delta","item_id":"item-b","delta":"{\"path\":\"b\"}"}` + "\n\n" + stop
		result, err := decodeStream(strings.NewReader(fixture), responsesAdapter{}.decoder(), nil)
		want := []Call{{ID: "call-a", Name: "Read", Arguments: "{}"}, {ID: "call-b", Name: "Read", Arguments: `{"path":"b"}`}}
		if err != nil || !reflect.DeepEqual(result.Message.Calls, want) {
			t.Fatalf("arguments attached to the wrong tool: %+v, %v", result.Message.Calls, err)
		}
	})
	t.Run("renumbered done item replaces its interim call", func(t *testing.T) {
		fixture := first +
			`data: {"type":"response.output_item.done","output_index":2,"item":{"type":"function_call","call_id":"call-a","name":"Read","arguments":"{\"path\":\"a\"}"}}` + "\n\n" + stop
		result, err := decodeStream(strings.NewReader(fixture), responsesAdapter{}.decoder(), nil)
		if err != nil || len(result.Message.Calls) != 1 || result.Message.Calls[0].Arguments != `{"path":"a"}` {
			t.Fatalf("done item lost or duplicated: %+v, %v", result.Message.Calls, err)
		}
	})
	t.Run("completed message displaces interim call", func(t *testing.T) {
		fixture := first +
			`data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","content":[{"type":"output_text","text":"ok"}]}}` + "\n\n" + stop
		result, err := decodeStream(strings.NewReader(fixture), responsesAdapter{}.decoder(), nil)
		if err != nil || result.Message.Text != "ok" || len(result.Message.Calls) != 0 {
			t.Fatalf("stale call survived a completed item: %+v, %v", result.Message, err)
		}
	})
	for _, tc := range []struct{ name, event string }{
		{"conflicting item id", `{"type":"response.function_call_arguments.delta","item_id":"item-b","output_index":0,"delta":"{}"}`},
		{"reused index", `{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","call_id":"call-c","name":"Write"}}`},
		{"duplicate call id", `{"type":"response.output_item.added","output_index":2,"item":{"type":"function_call","call_id":"call-b","name":"Write"}}`},
		{"ambiguous arguments", `{"type":"response.function_call_arguments.delta","delta":"{}"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := first + second + "data: " + tc.event + "\n\n" + stop
			result, err := decodeStream(strings.NewReader(fixture), responsesAdapter{}.decoder(), nil)
			if err == nil || len(result.Message.Calls) != 0 || result.Message.Continuation != nil {
				t.Fatalf("ambiguous batch published: %+v, %v", result.Message, err)
			}
		})
	}
}

func TestResponsesFinalOutputExcludesInterimCalls(t *testing.T) {
	for _, output := range []string{
		`[]`,
		`[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Finished"}]}]`,
		`[{"type":"function_call","call_id":"final","name":"Read","arguments":"{}"}]`,
	} {
		t.Run(output, func(t *testing.T) {
			fixture := `data: {"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","call_id":"stale","name":"Write"}}` + "\n\n" +
				`data: {"type":"response.function_call_arguments.delta","output_index":1,"delta":"{}"}` + "\n\n" +
				`data: {"type":"response.completed","response":{"status":"completed","output":` + output + `}}` + "\n\n"
			result, err := decodeStream(strings.NewReader(fixture), responsesAdapter{}.decoder(), nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, call := range result.Message.Calls {
				if call.ID == "stale" {
					t.Fatal("final response resurrected an excluded tool call")
				}
			}
			if result.Message.Continuation != nil && strings.Contains(string(result.Message.Continuation.data), "stale") {
				t.Fatal("continuation replay contains an excluded call")
			}
			if strings.Contains(output, `"final"`) && (len(result.Message.Calls) != 1 || result.Message.Calls[0].ID != "final") {
				t.Fatalf("final call missing: %+v", result.Message.Calls)
			}
		})
	}
}
