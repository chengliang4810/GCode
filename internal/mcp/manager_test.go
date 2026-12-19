package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMCPManagerDiscoveryExposureAndConnectionLifecycle(t *testing.T) {
	var starts, stops, calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			stops.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		request := fixtureRequest(t, r)
		switch request.Method {
		case "initialize":
			starts.Add(1)
			w.Header().Set("Mcp-Session-Id", "owner")
			fixtureResult(w, request, map[string]any{"protocolVersion": LatestHandshakeVersion, "capabilities": map[string]any{"tools": map[string]any{}, "resources": map[string]any{}}, "instructions": "Project exploration\nPrivate details"})
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			var tools []map[string]any
			for _, name := range []string{"Find-Files", "remove", "echo"} {
				tools = append(tools, map[string]any{"name": name, "description": name + " files", "inputSchema": map[string]string{"type": "object"}})
			}
			fixtureResult(w, request, map[string]any{"tools": tools})
		case "tools/call":
			calls.Add(1)
			if request.Params.(map[string]any)["name"] != "Find-Files" {
				t.Error("original server tool name lost")
			}
			fixtureResult(w, request, map[string]any{"content": []map[string]string{{"type": "text", "text": "matched"}}})
		case "resources/list":
			fixtureResult(w, request, map[string]any{"resources": []Resource{{URI: "example://docs", Name: "Documentation"}}})
		case "resources/read":
			fixtureResult(w, request, map[string]any{"contents": []ResourceContents{{URI: "example://docs", Text: "Resource body"}}})
		default:
			t.Errorf("unexpected MCP method %q", request.Method)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	var manager Manager
	defer manager.Close()
	config := Config{Name: "Project-Tools", ID: "project", URL: server.URL, ToolExposure: ExposureRules{{"remove", "hidden"}, {"echo", "direct"}}}
	dir := t.TempDir()
	load := func(owner string, configs ...Config) map[string]Tool {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		tools, warnings, err := manager.Tools(ctx, owner, dir, configs)
		if err != nil || len(warnings) > 0 {
			t.Fatalf("tools: %v %v", err, warnings)
		}
		byName := map[string]Tool{}
		for _, tool := range tools {
			byName[tool.Definition().Name] = tool
		}
		return byName
	}
	run := func(tools map[string]Tool, name, input string) string {
		t.Helper()
		tool := tools[name]
		if tool == nil {
			t.Fatalf("missing %q", name)
		}
		out, err := tool.Execute(context.Background(), dir, json.RawMessage(input))
		if err != nil {
			t.Fatal(err)
		}
		return out.Text
	}
	tools := load("first", config)
	const name = "mcp__project_tools__find_files"
	if tools[name] == nil || manager.Active("first", name) || !manager.Active("first", "mcp__project_tools__echo") || tools["mcp__project_tools__remove"] != nil {
		t.Fatal("invalid initial tool visibility")
	}
	if !strings.Contains(manager.Instructions("first"), "Project exploration") || strings.Contains(manager.Instructions("first"), "Private details") {
		t.Fatal("missing server summary")
	}
	if !strings.Contains(run(tools, "tool_search", `{"query":"find files","limit":1}`), name) || !manager.Active("first", name) {
		t.Fatal("search did not activate tool")
	}
	if !strings.Contains(run(tools, name, "{}"), "matched") || calls.Load() != 1 {
		t.Fatal("tool invocation failed")
	}
	run(tools, "tool_search", `{"query":"mcp resource"}`)
	if !manager.Active("first", "list_mcp_resources") || !strings.Contains(run(tools, "list_mcp_resources", "{}"), "Documentation") {
		t.Fatal("resource listing failed")
	}
	if !strings.Contains(run(tools, "read_mcp_resource", `{"server":"Project-Tools","uri":"example://docs"}`), "Resource body") {
		t.Fatal("resource read failed")
	}
	load("first", config)
	if starts.Load() != 1 || !manager.Active("first", name) {
		t.Fatalf("client not reused starts=%d", starts.Load())
	}
	load("second", config)
	if starts.Load() != 2 || manager.Active("second", name) {
		t.Fatal("cross-session activation")
	}
	closeFirst := manager.Detach("first")
	if closeFirst == nil || manager.Detach("first") != nil || stops.Load() != 0 || manager.Instructions("first") != "" {
		t.Fatal("detach must only remove the session from the manager")
	}
	load("first", config)
	closeFirst()
	if stops.Load() != 1 || starts.Load() != 3 || manager.Instructions("first") == "" {
		t.Fatalf("detached cleanup affected the replacement session: stops=%d starts=%d", stops.Load(), starts.Load())
	}
	manager.Release("first")
	if stops.Load() != 2 {
		t.Fatalf("release count %d", stops.Load())
	}
	config.Disabled = true
	if len(load("second", config)) != 0 || stops.Load() != 3 {
		t.Fatalf("disabled server remained active, stopped=%d", stops.Load())
	}
	manager.Close()
	if _, _, err := manager.Tools(context.Background(), "closed", dir, nil); err == nil {
		t.Fatal("closed manager accepted session")
	}
}

func TestMCPManagerUnavailableServerDoesNotAbortSession(t *testing.T) {
	var manager Manager
	defer manager.Close()
	cwd := t.TempDir()
	tools, warnings, err := manager.Tools(context.Background(), "session", cwd, []Config{{Name: "missing", ID: "missing", Command: "nonexistent-gcode-mcp-server"}})
	if err != nil || len(warnings) != 1 || len(tools) != 0 {
		t.Fatalf("server failure: %v %v", warnings, err)
	}
}

func TestMCPManagerRefreshesOnNotificationAndClosesListener(t *testing.T) {
	var requests, starts atomic.Int32
	first, notify, closed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			close(first)
			select {
			case <-notify:
			case <-r.Context().Done():
				return
			}
			fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/tools/list_changed\",\"params\":{}}\n\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			close(closed)
			return
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
			return
		}
		request := fixtureRequest(t, r)
		switch request.Method {
		case "initialize":
			starts.Add(1)
			w.Header().Set("Mcp-Session-Id", "watch")
			fixtureResult(w, request, map[string]any{"protocolVersion": LatestHandshakeVersion, "capabilities": map[string]any{"tools": map[string]bool{"listChanged": true}}})
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			name := fmt.Sprintf("lookup_%d", requests.Add(1))
			fixtureResult(w, request, map[string]any{"tools": []map[string]any{{"name": name, "inputSchema": map[string]string{"type": "object"}}}})
		default:
			t.Errorf("unexpected method %q", request.Method)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	var manager Manager
	defer manager.Close()
	config := []Config{{Name: "watch", ID: "watch", URL: server.URL, Exposure: "direct"}}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	load := func() string {
		t.Helper()
		tools, warnings, err := manager.Tools(ctx, "session", "", config)
		if err != nil || len(warnings) > 0 || len(tools) != 1 {
			t.Fatalf("discovery: %v %v", err, warnings)
		}
		return tools[0].Definition().Name
	}
	if name := load(); name != "mcp__watch__lookup_1" {
		t.Fatal(name)
	}
	select {
	case <-first:
	case <-ctx.Done():
		t.Fatal("not subscribed to tool changes")
	}
	close(notify)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for load() != "mcp__watch__lookup_2" {
		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatal("tool discovery did not refresh")
		}
	}
	manager.Release("session")
	select {
	case <-closed:
	case <-ctx.Done():
		t.Fatal("listener was not stopped")
	}
	if requests.Load() != 2 || starts.Load() != 1 {
		t.Fatalf("discovery=%d, connections=%d", requests.Load(), starts.Load())
	}
}
