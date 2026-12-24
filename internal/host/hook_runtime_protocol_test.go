package host

import (
	"context"
	"encoding/json"
	registry "gcode/internal/providers"
	"gcode/internal/session/hooks"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	sessions "gcode/internal/session"
	"gcode/internal/session/compaction"
)

func TestHookRuntimeAgentFiltersMCPNamesForBoundProtocol(t *testing.T) {
	for _, protocol := range []model.Protocol{model.Chat, model.Responses, model.Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			longName := "mcp__fixture__" + strings.Repeat("x", 70)
			selected := longName
			if protocol == model.Chat {
				selected = "mcp__fixture__short"
			}
			var modelCalls, toolCalls atomic.Int32
			core, cwd := goalTestCore(t, protocol, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := subagentRequest(t, r)
				raw, _ := json.Marshal(body)
				if !strings.Contains(string(raw), "discovery diagnostic fixture") {
					t.Error("hook lost discovery diagnostics")
				}
				if modelCalls.Add(1) == 1 {
					var names []string
					for _, rawTool := range body["tools"].([]any) {
						tool := rawTool.(map[string]any)
						if protocol == model.Chat {
							tool = tool["function"].(map[string]any)
						}
						names = append(names, tool["name"].(string))
					}
					if !slices.Contains(names, "mcp__fixture__short") || slices.Contains(names, longName) != (protocol != model.Chat) {
						t.Errorf("incorrect hook tool catalog: %v", names)
					}
					if protocol == model.Chat && !strings.Contains(string(raw), "limit 64") {
						t.Error("hook verifier did not receive protocol skip reason")
					}
					subagentWireCall(w, protocol, selected, `{}`)
					return
				}
				if !strings.Contains(string(raw), "HOOK MCP EXECUTED") {
					t.Error("tool execution evidence did not return to hook verifier")
				}
				subagentText(w, protocol, `{"ok":true}`)
			}))
			provider, configured, err := registry.Resolve(core.providers, "goal/model")
			if err != nil {
				t.Fatal(err)
			}
			gateway, err := core.client.Bind(provider, configured)
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				var request struct {
					ID     uint64
					Method string
					Params map[string]any
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					return
				}
				if request.ID == 0 {
					w.WriteHeader(http.StatusAccepted)
					return
				}
				result := map[string]any{}
				switch request.Method {
				case "initialize":
					result["protocolVersion"] = "2025-11-25"
				case "tools/list":
					var list []map[string]any
					for _, name := range []string{"short", strings.Repeat("x", 70)} {
						list = append(list, map[string]any{"name": name, "inputSchema": map[string]string{"type": "object"}})
					}
					result["tools"] = list
				case "tools/call":
					toolCalls.Add(1)
					if "mcp__fixture__"+request.Params["name"].(string) != selected {
						t.Error("hook invoked incorrect tool")
					}
					result["content"] = []any{map[string]string{"type": "text", "text": "HOOK MCP EXECUTED"}}
				default:
					t.Error("unexpected method " + request.Method)
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
			}))
			defer server.Close()
			input := contracts.MCPServerInput{Name: "fixture", ID: "fixture", URL: server.URL, Transport: "http", Enabled: true}
			saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &input})
			tools, _, err := core.loadMCPTools(t.Context(), core.storage.ConfigDirectory(), contracts.Session{ID: "protocol", CWD: cwd}, nil)
			if err != nil {
				t.Fatal(err)
			}
			evaluate := hooks.Evaluator(hooks.Options{Model: gateway, Protocol: provider.Protocol, Tools: tools, Warnings: []string{"discovery diagnostic fixture"}}, contracts.Session{})
			result, err := evaluate(context.Background(), contracts.HookRule{Type: "agent", Model: "haiku", Prompt: "Verify using MCP."}, agent.HookInput{CWD: cwd})
			if err != nil || result.Output != `{"ok":true}` || modelCalls.Load() != 2 || toolCalls.Load() != 1 {
				t.Fatalf("hook verifier result=%+v error=%v models=%d tools=%d", result, err, modelCalls.Load(), toolCalls.Load())
			}
		})
	}
}

func TestHookRuntimeCompactionRetainsMCPDiagnosticsAtModelBoundary(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		data, _ := json.Marshal(body)
		if strings.Count(string(data), "MCP skipped fixture") != 1 || !strings.Contains(string(data), "new warning") {
			t.Error("compaction dropped MCP diagnostics")
		}
		subagentText(w, model.Chat, "Summary.")
	}))
	backend := boundHookModel(t, core)
	var history []model.Message
	for range 6 {
		history = append(history, model.Message{Role: "user", Text: "Earlier work"})
	}
	request := model.Request{History: history}
	sessions.Prompt{Directory: t.TempDir(), Warnings: []string{"MCP skipped fixture"}}.Apply(&request, "current goal")
	sessions.AppendWarnings(&request, []string{"MCP skipped fixture", "new warning"})
	_, err := compaction.Compact(context.Background(), backend, request, compaction.Limits{}, false)
	if err != nil {
		t.Fatal(err)
	}
}
