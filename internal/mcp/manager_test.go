package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/model"
)

func TestMCPManagerCrossServerToolNames(t *testing.T) {
	operations := map[string]string{"a": "b__c", "a__b": "c", "a_b": "c"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		service := strings.TrimPrefix(r.URL.Path, "/")
		request := fixtureRequest(t, r)
		switch request.Method {
		case "initialize":
			fixtureResult(w, request, map[string]any{"protocolVersion": LatestHandshakeVersion})
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			fixtureResult(w, request, map[string]any{"tools": []any{map[string]any{
				"name": operations[service], "description": "lookup " + service, "inputSchema": map[string]string{"type": "object"},
			}}})
		case "tools/call":
			called := request.Params.(map[string]any)["name"].(string)
			fixtureResult(w, request, map[string]any{"content": []map[string]string{{"type": "text", "text": service + "/" + called}}})
		default:
			t.Errorf("unexpected MCP method %q", request.Method)
		}
	}))
	defer server.Close()
	root, dir := t.TempDir(), t.TempDir()
	var settings Settings
	for name := range operations {
		settings.Servers = append(settings.Servers, Config{Name: name, ID: name, URL: server.URL + "/" + name, Exposure: "deferred"})
	}
	if err := settings.Save(root); err != nil {
		t.Fatal(err)
	}
	settings, err := ReadSettings(root, dir)
	if err != nil || len(settings.Warnings) != 0 || len(settings.Servers) != len(operations) {
		t.Fatalf("settings: %v, %v", err, settings.Warnings)
	}
	var manager Manager
	defer manager.Close()
	load := func() []Tool {
		t.Helper()
		tools, warnings, err := manager.Tools(t.Context(), "owner", dir, settings.Servers)
		if err != nil || len(warnings) != 0 {
			t.Fatalf("discovery: %v, %v", err, warnings)
		}
		return tools
	}
	tools := load()
	chat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools []struct{ Function struct{ Name string } }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Tools) != 1 || body.Tools[0].Function.Name != "tool_search" {
			t.Errorf("initial tool exposure: %+v, %v", body.Tools, err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer chat.Close()
	provider := model.Provider{ID: "chat", Name: "Chat", Protocol: model.Chat, BaseURL: chat.URL, Models: []model.Model{{ID: "local"}}}
	gateway, err := model.NewClient().Bind(provider, provider.Models[0])
	if err != nil {
		t.Fatal(err)
	}
	var reply string
	options := agent.Options{
		Model: gateway, Request: model.Request{History: []model.Message{{Role: "user", Text: "hello"}}},
		ToolAllowed: func(name string) bool { return manager.Active("owner", name) },
		Emit:        func(agent.Event) error { return nil },
		Record:      func(m model.Message) error { reply = m.Text; return nil },
	}
	var search Tool
	for _, tool := range tools {
		options.Tools = append(options.Tools, tool)
		if tool.Definition().Name == "tool_search" {
			search = tool
		}
	}
	if err := agent.Run(t.Context(), options); err != nil || reply != "ok" || search == nil {
		t.Fatalf("ordinary chat: %q, %v", reply, err)
	}
	output, err := search.Execute(t.Context(), dir, json.RawMessage(`{"query":"lookup"}`))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, tool := range tools {
		d := tool.Definition()
		if d.Name == "tool_search" {
			continue
		}
		service := strings.TrimPrefix(d.Description, "lookup ")
		names[service] = d.Name
		if !manager.Active("owner", d.Name) || !strings.Contains(output.Text, "- "+d.Name+": ") {
			t.Errorf("tool missing from search: %q, %q", d.Name, output.Text)
		}
		result, err := tool.Execute(t.Context(), dir, json.RawMessage(`{}`))
		if err != nil || strings.TrimSpace(result.Text) != service+"/"+operations[service] {
			t.Errorf("wrong route for %s: %q, %v", d.Name, result.Text, err)
		}
	}
	if len(names) != 3 || names["a_b"] != "mcp__a_b__c" || names["a"] == names["a__b"] {
		t.Fatal(names)
	}
	slices.Reverse(settings.Servers)
	for _, tool := range load() {
		d := tool.Definition()
		if d.Name != "tool_search" && (names[strings.TrimPrefix(d.Description, "lookup ")] != d.Name || !manager.Active("owner", d.Name)) {
			t.Fatalf("reordering changed name or activation: %+v", d)
		}
	}
	for i := range settings.Servers {
		if settings.Servers[i].Name == "a__b" {
			settings.Servers[i].ToolExposure = ExposureRules{{"c", "hidden"}}
		}
	}
	visible := load()
	if len(visible) != 3 || !slices.ContainsFunc(visible, func(tool Tool) bool {
		return tool.Definition().Name == "mcp__a__b__c" && tool.Definition().Description == "lookup a"
	}) {
		t.Fatal("hidden tool still participates in naming")
	}
	for _, tool := range visible {
		if tool.Definition().Name == "tool_search" {
			search = tool
		}
	}
	const shared = "mcp__a__b__c"
	if _, err := search.Execute(t.Context(), dir, json.RawMessage(`{"query":"lookup"}`)); err != nil || !manager.Active("owner", shared) {
		t.Fatalf("remaining tool not activated: %v", err)
	}
	for i := range settings.Servers {
		c := &settings.Servers[i]
		c.ToolExposure = nil
		if c.Name == "a" {
			c.Exposure = "hidden"
		}
	}
	load()
	if manager.Active("owner", shared) {
		t.Fatal("new route inherited activation of a different tool")
	}
	if _, err := search.Execute(t.Context(), dir, json.RawMessage(`{"query":"lookup"}`)); err != nil || manager.Active("owner", shared) {
		t.Fatalf("stale search activated a different tool: %v", err)
	}
	for i := range settings.Servers {
		if settings.Servers[i].Name == "a" {
			settings.Servers[i].Exposure = "direct"
		}
	}
	mixed := load()
	if len(mixed) != 4 || !manager.Active("owner", names["a"]) || manager.Active("owner", names["a__b"]) {
		t.Fatal("direct and deferred tools did not retain independent exposure")
	}
}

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
	search := tools["tool_search"].(SearchTool)
	listing := search.Listings().Text()
	if !strings.Contains(listing, "Project exploration") || strings.Contains(listing, "Private details") || !strings.Contains(listing, name) || strings.Contains(listing, "mcp__project_tools__remove") || strings.Contains(listing, "mcp__project_tools__echo") {
		t.Fatal("unexpected deferred listing", listing)
	}
	if denied := search.Restrict(map[string]bool{}).Listings(); len(denied) != 0 {
		t.Fatal("restricted listing leaked", denied)
	}
	if resources := search.Restrict(map[string]bool{"list_mcp_resources": true}).Listings().Text(); !strings.Contains(resources, "Project exploration") || strings.Contains(resources, name) {
		t.Fatal("restricted resource directory", resources)
	}
	if !strings.Contains(run(tools, "tool_search", `{"query":"find files","limit":1}`), name) || !manager.Active("first", name) {
		t.Fatal("search did not activate tool")
	}
	if strings.Contains(search.Listings().Text(), name) {
		t.Fatal("loaded tool still listed as deferred")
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
	prefix := tools[name].Definition()
	changed := prefix
	changed.Description += " changed"
	manager.RestoreDiscovery("second", []model.Tool{changed})
	if manager.Active("second", name) {
		t.Fatal("restored a changed tool")
	}
	manager.RestoreDiscovery("second", []model.Tool{prefix})
	if !manager.Active("second", name) || manager.Active("second", "list_mcp_resources") {
		t.Fatal("side chat should restore only discovered tools from its copied prompt")
	}
	closeFirst := manager.Detach("first")
	if closeFirst == nil || manager.Detach("first") != nil || stops.Load() != 0 || manager.lookup("first") != nil {
		t.Fatal("detach must only remove the session from the manager")
	}
	load("first", config)
	closeFirst()
	if stops.Load() != 1 || starts.Load() != 3 || manager.lookup("first") == nil {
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
