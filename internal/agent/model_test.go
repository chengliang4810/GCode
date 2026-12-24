package agent

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/model"
)

func TestAgentUsesModelInterfaceForRealToolRoundTrip(t *testing.T) {
	workspace := t.TempDir()
	tools := testTools(t)
	names := make([]string, len(tools))
	for i, tool := range tools {
		names[i] = tool.Definition().Name
	}
	slices.Sort(names)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tools    []struct{ Function struct{ Name string } }
			Messages []struct {
				Role, Content string
				CallID        string `json:"tool_call_id"`
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Errorf("model request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if len(req.Tools) != len(tools) || req.Messages[0].Role != "system" || req.Messages[0].Content != "uniform instructions" {
			t.Error("request lost tools or instructions")
		}
		for i, tool := range req.Tools {
			if i >= len(names) || tool.Function.Name != names[i] {
				t.Errorf("tool %d is %q", i, tool.Function.Name)
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"write-1","function":{"name":"write","arguments":"{\"path\":\"proof.txt\",\"content\":\"written by agent\"}"}}]},"finish_reason":"tool_calls"}]}

data: [DONE]

`)
			return
		}
		last := req.Messages[len(req.Messages)-1]
		if last.Role != "tool" || last.CallID != "write-1" || !strings.Contains(last.Content, "Wrote") {
			t.Errorf("missing tool result: %+v", last)
		}
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"complete"},"finish_reason":"stop"}]}

data: [DONE]

`)
	}))
	defer server.Close()
	p := model.Provider{ID: "p", Name: "P", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "m"}}}
	gateway, err := model.NewClient().Bind(p, p.Models[0])
	if err != nil {
		t.Fatal(err)
	}
	var recorded []model.Message
	err = Run(t.Context(), Options{
		Model: gateway, CWD: workspace, Tools: tools,
		Request: model.Request{
			System:  "uniform instructions",
			History: []model.Message{{Role: "user", Text: "write proof"}},
		},
		Record: func(message model.Message) error {
			recorded = append(recorded, message)
			return nil
		},
		Emit: func(Event) error { return nil },
	})
	data, readErr := os.ReadFile(filepath.Join(workspace, "proof.txt"))
	if err != nil || readErr != nil || string(data) != "written by agent" ||
		calls.Load() != 2 || len(recorded) != 3 || recorded[1].IsError || recorded[2].Text != "complete" {
		t.Fatalf("model tool loop failed: err=%v read=%v data=%s history=%+v", err, readErr, data, recorded)
	}
}
