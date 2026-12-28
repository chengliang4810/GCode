package host

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestEmbeddedRipgrepThroughThreeProtocols(t *testing.T) {
	for _, protocol := range []model.Protocol{model.Chat, model.Responses, model.Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				text := string(body)
				var request struct {
					Tools []struct {
						Name     string `json:"name"`
						Function struct {
							Name string `json:"name"`
						} `json:"function"`
					} `json:"tools"`
				}
				if err := json.Unmarshal(body, &request); err != nil {
					t.Error(err)
					return
				}
				names := map[string]int{}
				for _, tool := range request.Tools {
					name := tool.Name
					if name == "" {
						name = tool.Function.Name
					}
					names[name]++
				}
				for name, want := range map[string]int{"web_search": 1, "web_fetch": 1, "shell": 1, "glob": 1, "grep": 1, "Glob": 0, "Grep": 0, "ListDirectory": 0} {
					if names[name] != want {
						t.Errorf("registry %s: got %d, want %d", name, names[name], want)
					}
				}
				w.Header().Set("Content-Type", "text/event-stream")
				switch requests.Add(1) {
				case 1:
					emitSearchCall(w, protocol, "list", "glob", `{"pattern":"**/*.go","path":"src"}`)
				case 2:
					if !strings.Contains(text, "src/main.go") || !strings.Contains(text, "src/deep/other.go") {
						t.Errorf("model did not receive actual glob results: %s", text)
					}
					emitSearchCall(w, protocol, "search", "grep", `{"pattern":"SearchNeedle","path":"src","glob":"*.go","output_mode":"content"}`)
				case 3:
					if !strings.Contains(text, "src/main.go:2:func SearchNeedle() {}") {
						t.Errorf("model did not receive actual grep content: %s", text)
					}
					emitSearchCompletion(w, protocol)
				default:
					t.Error("unexpected extra model step")
				}
			}))
			defer server.Close()
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "src", "deep"), 0700); err != nil {
				t.Fatal(err)
			}
			for name, content := range map[string]string{
				"src/main.go":       "package demo\nfunc SearchNeedle() {}\n",
				"src/deep/other.go": "package deep\n", "outside.go": "SearchNeedle outside scope",
			} {
				if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			store, err := storage.Open(storage.Options{Home: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			core, err := openTestHost(t, Options{Storage: store})
			if err != nil {
				_ = store.Close()
				t.Fatal(err)
			}
			defer core.Close()
			ctx := context.Background()
			provider := model.Provider{
				ID: "p", Name: "Custom", Protocol: protocol, BaseURL: server.URL,
				Models: []model.Model{{ID: "m"}},
			}
			if err := core.SaveProvider(ctx, contracts.SaveProvider{
				Provider: &contracts.ProviderInput{Provider: provider},
			}); err != nil {
				t.Fatal(err)
			}
			if err := core.CreateProject(ctx, contracts.CreateProject{
				ProjectCreate: &contracts.ProjectCreate{Path: root, Name: "Search fixture"},
			}); err != nil {
				t.Fatal(err)
			}
			before, _ := core.Snapshot(ctx)
			if err := core.SendMessage(ctx, contracts.SendMessage{ProjectID: before.Projects[0].ID, ModelID: "p/m", Text: "search files"}); err != nil {
				t.Fatal(err)
			}
			summary, err := core.Snapshot(ctx)
			if err != nil || len(summary.Sessions) != 1 {
				t.Fatalf("conversation was not created: %+v, %v", summary.Sessions, err)
			}
			sid := summary.Sessions[0].ID
			releaseView := pinSessionView(t, core, sid)
			defer releaseView()
			waitIdle(t, core, sid)
			after, err := core.Snapshot(ctx, sid)
			if err != nil {
				t.Fatal(err)
			}
			core.mu.Lock()
			historyCount := len(core.journal.Transcripts[sid].History)
			core.mu.Unlock()
			if requests.Load() != 3 || after.Sessions[0].LastOutcome != "completed" ||
				historyCount != 6 {
				t.Fatalf("search round trip failed: %+v", after.Runs)
			}
			kinds := map[string]contracts.ToolKind{}
			for _, message := range after.Messages[sid] {
				for _, block := range message.Blocks {
					if block.Tool != nil {
						kinds[block.Tool.Name] = block.Tool.Kind
						if block.Tool.Status != "completed" || block.Tool.IsError {
							t.Fatalf("search tool failed: %+v", block.Tool)
						}
					}
				}
			}
			if len(kinds) != 2 || kinds["glob"] != contracts.ToolGlob || kinds["grep"] != contracts.ToolGrep {
				t.Fatalf("search tool projection lost its kind: %+v", kinds)
			}
		})
	}
}

func TestNormalTurnIncludesWebAndEditingTools(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		tools := map[string]int{}
		for _, raw := range body["tools"].([]any) {
			tools[raw.(map[string]any)["function"].(map[string]any)["name"].(string)]++
		}
		if tools["web_search"] != 1 || tools["web_fetch"] != 1 || tools["write"] != 1 || tools["edit"] != 1 {
			t.Errorf("unexpected tools: %v", tools)
		}
		calls.Add(1)
		subagentText(w, model.Chat, "Tools checked.")
	}))
	defer server.Close()
	core, _ := subagentCore(t, server.URL, server.URL, model.Chat)
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	err = core.SendMessage(t.Context(), contracts.SendMessage{ProjectID: state.Projects[0].ID, ModelID: "parent/parent-model", Text: "Explore"})
	if err != nil {
		t.Fatal(err)
	}
	waitSubagentState(t, core, func(s contracts.Snapshot) bool { return len(s.Runs) == 1 && runsFinished(s) })
	if calls.Load() != 1 {
		t.Fatalf("provider calls: %d", calls.Load())
	}
}

func TestLiveWebSearchReturnsLinksToModel(t *testing.T) {
	if os.Getenv("GCODE_LIVE_WEB") != "1" {
		t.Skip("set GCODE_LIVE_WEB=1 to reach the network")
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		if calls.Add(1) == 1 {
			w.Header().Set("Content-Type", "text/event-stream")
			emitSearchCall(w, model.Chat, "search", "web_search", `{"query":"Go programming language documentation","num_results":2}`)
			return
		}
		wire, _ := json.Marshal(body["messages"])
		if !strings.Contains(string(wire), "https://") || !strings.Contains(string(wire), "result(s) for") {
			t.Error("no web search links in conversation")
		}
		subagentText(w, model.Chat, "Search complete.")
	}))
	defer server.Close()
	core, _ := subagentCore(t, server.URL, server.URL, model.Chat)
	startSubagentParent(t, core)
	waitSubagentState(t, core, func(s contracts.Snapshot) bool { return len(s.Runs) == 1 && runsFinished(s) })
	if calls.Load() != 2 {
		t.Fatalf("provider calls: %d", calls.Load())
	}
}

func emitSearchCall(w http.ResponseWriter, protocol model.Protocol, id, name, arguments string) {
	switch protocol {
	case model.Chat:
		sendSSE(w, map[string]any{"choices": []any{map[string]any{
			"delta": map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": id, "function": map[string]any{"name": name, "arguments": arguments},
			}}}, "finish_reason": "tool_calls",
		}}})
		fmt.Fprint(w, "data: [DONE]\n\n")
	case model.Responses:
		sendSSE(w, map[string]any{
			"type": "response.completed", "response": map[string]any{
				"status": "completed", "output": []any{map[string]any{
					"type": "function_call", "call_id": id, "name": name, "arguments": arguments,
				}},
			},
		})
	case model.Messages:
		var input map[string]any
		_ = json.Unmarshal([]byte(arguments), &input)
		sendSSE(w, map[string]any{
			"type": "content_block_start", "index": 0,
			"content_block": map[string]any{"type": "tool_use", "id": id, "name": name, "input": input},
		})
		sendSSE(w, map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "tool_use"}})
		sendSSE(w, map[string]any{"type": "message_stop"})
	}
}

func emitSearchCompletion(w http.ResponseWriter, protocol model.Protocol) {
	switch protocol {
	case model.Chat:
		sendSSE(w, map[string]any{"choices": []any{map[string]any{
			"delta": map[string]any{"content": "search verified"}, "finish_reason": "stop",
		}}})
		fmt.Fprint(w, "data: [DONE]\n\n")
	case model.Responses:
		sendSSE(w, map[string]any{
			"type": "response.completed", "response": map[string]any{
				"status": "completed", "output": []any{map[string]any{
					"type": "message", "content": []any{map[string]any{"type": "output_text", "text": "search verified"}},
				}},
			},
		})
	case model.Messages:
		sendSSE(w, map[string]any{
			"type": "content_block_start", "index": 0,
			"content_block": map[string]any{"type": "text", "text": "search verified"},
		})
		sendSSE(w, map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn"}})
		sendSSE(w, map[string]any{"type": "message_stop"})
	}
}
