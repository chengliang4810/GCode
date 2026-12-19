package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/mcp"
)

func modernMCPFixture(t *testing.T, discovered, called *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Error("modern server received a session HTTP method")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var request struct {
			ID     uint64         `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		if request.Method == "initialize" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": -32601, "message": "initialize unsupported"}})
			return
		}
		meta, _ := request.Params["_meta"].(map[string]any)
		if r.Header.Get("Mcp-Method") != request.Method || meta["io.modelcontextprotocol/protocolVersion"] != mcp.ModernProtocolVersion {
			t.Errorf("production connection omitted stateless metadata: %s %v", request.Method, meta)
		}
		var result any
		switch request.Method {
		case "server/discover":
			discovered.Add(1)
			result = map[string]any{"resultType": "complete", "supportedVersions": []string{mcp.ModernProtocolVersion}, "capabilities": map[string]any{"tools": map[string]any{}}}
		case "tools/list":
			description := "Modern fixture echo"
			result = map[string]any{"resultType": "complete", "tools": []any{map[string]any{"name": "echo", "title": "回显结果", "description": description, "inputSchema": map[string]any{"type": "object"}}}}
		case "tools/call":
			called.Add(1)
			text := "MODERN MCP BUSINESS RESULT"
			structured := map[string]any{"ok": true}
			result = map[string]any{"resultType": "complete", "content": []any{map[string]any{"type": "text", "text": text}}, "structuredContent": structured}
		default:
			t.Errorf("modern-only server received unsupported method %s", request.Method)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": -32601, "message": "modern-only fixture does not initialize"}})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
	}))
}

func TestModernMCPProductionUserTestAndRuntimeConnection(t *testing.T) {
	var discovered, called atomic.Int32
	server := modernMCPFixture(t, &discovered, &called)
	defer server.Close()
	core, root := resourceCore(t)
	input := contracts.MCPServerInput{ID: "modern", Name: "modern", Transport: "http", URL: server.URL, Enabled: true}
	saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &input})
	if err := core.EditResource(context.Background(), contracts.EditResource{Action: contracts.TestMCP, ID: "modern"}); err != nil {
		t.Fatal(err)
	}
	state := waitResourceState(t, core, func(s contracts.Snapshot) bool {
		return len(s.UserResources.MCPServers) > 0 && s.UserResources.MCPServers[0].Test.State != "testing"
	})
	if state.UserResources.MCPServers[0].Test.State != "ready" {
		t.Fatalf("modern diagnostic failed: %+v", state.UserResources.MCPServers[0].Test)
	}
	tools, _, err := core.loadMCPTools(context.Background(), root, contracts.Session{ID: "session", CWD: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range tools {
		if tool.Definition().Name == "mcp__modern__echo" {
			found = true
			out, err := tool.Execute(context.Background(), "", json.RawMessage(`{}`))
			if err != nil || !strings.Contains(out.Text, "MODERN MCP BUSINESS RESULT") {
				t.Fatalf("modern tool not executed: %+v %v", out, err)
			}
		}
	}
	if !found || discovered.Load() != 2 || called.Load() != 1 {
		t.Fatalf("product path did not discover/call modern server: found=%v discovery=%d calls=%d", found, discovered.Load(), called.Load())
	}
}
