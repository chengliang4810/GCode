package host

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/mcp"
	"gcode/internal/model"
	"gcode/internal/session"
)

const sharedMCPName = "mcp__a__b__c"

func servePolicyTools(t *testing.T, core *Host, exposure string, calls *atomic.Int32) {
	t.Helper()
	operations := map[string]string{"a": "b__c", "a__b": "c", "a_b": "c"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		service := strings.TrimPrefix(r.URL.Path, "/")
		var req struct {
			ID     uint64
			Method string
			Params struct{ Name string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": mcp.LatestHandshakeVersion}
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
			return
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{
				"name": operations[service], "description": "lookup " + service,
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"path": map[string]string{"type": "string"}}},
			}}}
		case "tools/call":
			calls.Add(1)
			if service != "a_b" || req.Params.Name != "c" {
				t.Errorf("forbidden MCP call reached %s/%s", service, req.Params.Name)
			}
			result = map[string]any{"content": []map[string]string{{"type": "text", "text": "control executed"}}}
		default:
			t.Errorf("unexpected method %s", req.Method)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	t.Cleanup(server.Close)
	for name := range operations {
		input := contracts.MCPServerInput{Name: name, ID: name, URL: server.URL + "/" + name, Transport: "http", Exposure: exposure, Enabled: true}
		saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &input})
	}
}

func policyToolNames(body map[string]any) []string {
	var names []string
	tools, _ := body["tools"].([]any)
	for _, raw := range tools {
		function := raw.(map[string]any)["function"].(map[string]any)
		name := function["name"].(string)
		if strings.HasPrefix(name, "mcp__") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func TestMCPSubagentDenialSurvivesNameCollision(t *testing.T) {
	var parent, child, calls atomic.Int32
	var forced atomic.Value
	core, cwd := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		messages, _ := json.Marshal(body["messages"])
		names := policyToolNames(body)
		if !strings.Contains(string(messages), "Subagent task instructions:") {
			switch parent.Add(1) {
			case 1:
				subagentWireCall(w, model.Chat, "tool_search", `{"query":"lookup"}`)
			case 2:
				if len(names) != 3 || !strings.HasPrefix(names[0], sharedMCPName+"_") {
					t.Errorf("parent tools = %v", names)
					subagentText(w, model.Chat, "missing tools")
					return
				}
				forced.Store(names[0])
				subagentCall(w, `{"agent":"restricted","task":"look up the permitted item"}`)
			default:
				subagentText(w, model.Chat, "finished")
			}
			return
		}
		switch child.Add(1) {
		case 1:
			subagentWireCall(w, model.Chat, "tool_search", `{"query":"lookup"}`)
		case 2:
			if !slices.Equal(names, []string{"mcp__a_b__c"}) || strings.Contains(string(messages), sharedMCPName) {
				t.Errorf("denied tools leaked through tool_search or model definitions: %v", names)
			}
			goalResponse(w, model.Chat, "", &model.Call{ID: "forced", Name: forced.Load().(string), Arguments: `{}`}, true)
		case 3:
			if !strings.Contains(string(messages), "unknown tool") {
				t.Error("a model-supplied denied name was still registered")
			}
			goalResponse(w, model.Chat, "", &model.Call{ID: "allowed", Name: "mcp__a_b__c", Arguments: `{}`}, true)
		default:
			if !strings.Contains(string(messages), "control executed") {
				t.Error("unrelated tool was blocked")
			}
			subagentText(w, model.Chat, "child finished")
		}
	}))
	servePolicyTools(t, core, "deferred", &calls)
	writeAgentFile(t, cwd, ".gcode/agents/restricted.md", "---\ndescription: Inspect permitted items\ntools: ['mcp__*', tool_search]\ndisallowedTools: ["+sharedMCPName+"]\n---\nInspect records.")
	sendGoal(t, core, "delegate the lookup")
	state := waitSubagentState(t, core, runsFinished)
	if parent.Load() != 3 || child.Load() != 4 || calls.Load() != 1 {
		t.Fatalf("parent=%d child=%d MCP calls=%d runs=%+v", parent.Load(), child.Load(), calls.Load(), state.Runs)
	}
}

func TestMCPExactHookSurvivesNameCollision(t *testing.T) {
	var requests, blocked, batches, calls atomic.Int32
	var sources, batchSources atomic.Uint32
	source := func(server, tool string) uint32 {
		switch {
		case server == "a" && tool == "b__c":
			return 1
		case server == "a__b" && tool == "c":
			return 2
		default:
			t.Errorf("unexpected MCP identity %q/%q", server, tool)
			return 0
		}
	}
	policy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input agent.HookInput
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if input.Event == contracts.HookPostToolBatch {
			if len(input.ToolCalls) == 1 && input.ToolCalls[0].ToolName == sharedMCPName {
				batches.Add(1)
				call := input.ToolCalls[0]
				batchSources.Or(source(call.MCPServerName, call.MCPToolName))
			}
			_, _ = w.Write([]byte(`{}`))
			return
		}
		if input.ToolName != sharedMCPName {
			t.Errorf("unstable hook tool_name %q", input.ToolName)
		}
		blocked.Add(1)
		sources.Or(source(input.MCPServerName, input.MCPToolName))
		_, _ = w.Write([]byte(`{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"MCP policy denied"}}`))
	}))
	defer policy.Close()
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		names := policyToolNames(body)
		if len(names) != 3 || names[0] == names[1] || names[2] != "mcp__a_b__c" {
			t.Errorf("catalog = %v", names)
			subagentText(w, model.Chat, "invalid catalog")
			return
		}
		n := requests.Add(1)
		if n <= 3 {
			name := names[n-1]
			goalResponse(w, model.Chat, "", &model.Call{ID: name, Name: name, Arguments: `{"path":"private/file"}`}, true)
			return
		}
		raw, _ := json.Marshal(body["messages"])
		if strings.Count(string(raw), "MCP policy denied") != 2 || !strings.Contains(string(raw), "control executed") {
			t.Error("model did not receive both denials and the allowed result")
		}
		subagentText(w, model.Chat, "finished")
	}))
	servePolicyTools(t, core, "direct", &calls)
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.Hooks = []contracts.HookRule{
		{ID: "deny", Enabled: true, Event: contracts.HookPreToolUse, Matcher: sharedMCPName, If: sharedMCPName + "(private/*)", Type: "http", URL: policy.URL},
		{ID: "batch", Enabled: true, Event: contracts.HookPostToolBatch, Type: "http", URL: policy.URL},
	}
	if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	sendGoal(t, core, "run the three lookups")
	state = waitSubagentState(t, core, runsFinished)
	if requests.Load() != 4 || blocked.Load() != 2 || batches.Load() != 2 || calls.Load() != 1 {
		t.Fatalf("requests=%d blocked=%d batches=%d MCP calls=%d runs=%+v", requests.Load(), blocked.Load(), batches.Load(), calls.Load(), state.Runs)
	}
	if sources.Load() != 3 || batchSources.Load() != 3 {
		t.Fatalf("hook did not receive both original identities: pre=%d batch=%d", sources.Load(), batchSources.Load())
	}
}

func TestMCPExactPolicyDoesNotBroadenAllowlist(t *testing.T) {
	core, root := resourceCore(t)
	var calls atomic.Int32
	servePolicyTools(t, core, "direct", &calls)
	tools, warnings, err := core.loadMCPTools(t.Context(), root, contracts.Session{ID: "policy", CWD: t.TempDir()}, nil)
	if err != nil || len(warnings) != 0 || len(tools) != 3 {
		t.Fatalf("tools=%d warnings=%v err=%v", len(tools), warnings, err)
	}
	var target string
	for _, tool := range tools {
		if def := tool.Definition(); def.MCP.Server == "a" {
			target = def.Name
		}
	}
	if target == "" || target == sharedMCPName {
		t.Fatalf("missing disambiguated target: %q", target)
	}
	for _, test := range []struct {
		name, allow, deny string
		want              []string
	}{
		{"ambiguous allow", sharedMCPName, "", nil},
		{"unique allow", target, "", []string{target}},
		{"group denial overrides unique allow", target, sharedMCPName, nil},
		{"argument denial", "mcp__*", sharedMCPName + "(private/*)", []string{"mcp__a_b__c"}},
		{"exact call denial", target, target, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			child := &contracts.SubagentProfile{Tools: []string{test.allow}}
			if test.deny != "" {
				child.DisallowedTools = []string{test.deny}
			}
			var names []string
			for _, tool := range (session.Prompt{Child: child}).SelectTools(slices.Clone(tools)) {
				names = append(names, tool.Definition().Name)
			}
			if !slices.Equal(names, test.want) {
				t.Fatalf("selected %v, want %v", names, test.want)
			}
		})
	}
	policy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"selected route blocked"}}`))
	}))
	defer policy.Close()
	rules := []struct{ matcher, condition string }{
		{target, target},
		{sharedMCPName, target + "(private/*)"},
		{target, sharedMCPName + "(private/*)"},
	}
	for _, test := range rules {
		runner := agent.NewHookRunner([]contracts.HookRule{{
			ID: "exact", Enabled: true, Event: contracts.HookPreToolUse, Matcher: test.matcher, If: test.condition, Type: "http", URL: policy.URL,
		}}, nil)
		for _, tool := range tools {
			def := tool.Definition()
			if def.Name != target && def.MCP.Server != "a_b" {
				continue
			}
			_, err := agent.ExecuteHookedTool(t.Context(), tool, "", json.RawMessage(`{"path":"private/file"}`), runner.Run, "policy")
			if def.Name == target {
				if err == nil || !strings.Contains(err.Error(), "selected route blocked") {
					t.Fatalf("exact hook %+v for %q: %v", test, def.Name, err)
				}
			} else if err != nil {
				t.Fatalf("unrelated call blocked by %+v: %v", test, err)
			}
		}
	}
	if int(calls.Load()) != len(rules) {
		t.Fatalf("expected one control call per rule, got %d", calls.Load())
	}
}
