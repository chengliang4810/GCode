package host

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestResourceDirectoriesAreExplicitAndSurviveReload(t *testing.T) {
	home, repo, project := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.Join(repo, "skills")
	writeResourceFile(t, root, "review/SKILL.md", "---\nname: review\ndescription: Check source\n---\nLAZY_INSTRUCTIONS")
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(home, "hook.input")
	output := `{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"RUN_CHECKS"}}`
	raw, err := json.Marshal(map[string]any{"hooks": map[string]any{"SessionStart": []any{map[string]any{
		"matcher": "startup|resume", "hooks": []any{map[string]any{"type": "command", "command": program, "args": []string{"-test.run=^TestEngineHookProcessHelper$", "--", "host-hook-helper", trace, output}}},
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	writeResourceFile(t, repo, "hooks/claude-codex-hooks.json", string(raw))
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		encoded, _ := json.Marshal(body)
		prompt := string(encoded)
		if !strings.Contains(prompt, "RUN_CHECKS") || !strings.Contains(prompt, "Check source") || strings.Contains(prompt, "LAZY_INSTRUCTIONS") {
			t.Error("unexpected hook context or eager skill body")
		}
		subagentText(w, model.Chat, "Checked.")
	}))
	toggle := func(kind contracts.EditResourceAction, path string, enabled bool) {
		t.Helper()
		if err := core.EditResource(t.Context(), contracts.EditResource{Action: kind, Path: path, Enabled: enabled}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func() contracts.UserResourceState {
		t.Helper()
		state, err := core.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return state.UserResources
	}
	toggle(contracts.ToggleSkillRoot, root, true)
	state := snapshot()
	if len(state.SkillRoots) != 1 || len(state.Skills) != 1 || len(state.HookRoots) != 0 {
		t.Fatalf("skill root did not stay passive: %+v", state)
	}
	toggle(contracts.ToggleSkillRoot, root, false)
	if len(snapshot().Skills) != 0 {
		t.Fatal("disabled skill root remained visible")
	}
	toggle(contracts.ToggleHookRoot, repo, true)
	toggle(contracts.ToggleMCPProject, project, true)
	if err := core.RefreshResources(t.Context(), contracts.RefreshResources{Action: contracts.ListResources}); err != nil {
		t.Fatal(err)
	}
	state = snapshot()
	if len(state.TrustedMCPProjects) != 1 || len(state.HookRoots) != 1 || len(state.Skills) != 1 {
		t.Fatalf("directory settings lost after reload %+v", state)
	}
	if _, err := os.Stat(trace); !os.IsNotExist(err) {
		t.Fatal("resource discovery ran a hook")
	}
	sendGoal(t, core, "Review this workspace")
	waitSubagentState(t, core, runsFinished)
	if _, err := os.Stat(trace); err != nil {
		t.Fatal(err)
	}
	toggle(contracts.ToggleHookRoot, repo, false)
	toggle(contracts.ToggleMCPProject, project, false)
	state = snapshot()
	if len(state.HookRoots) != 0 || len(state.TrustedMCPProjects) != 0 || len(state.Skills) != 0 {
		t.Fatal("directory removal did not update projection")
	}
	if _, err := os.Stat(filepath.Join(root, "review", "SKILL.md")); err != nil {
		t.Fatal("removing a skill root deleted user data")
	}
}

func TestMCPDeferredSearchLoadsToolOnNextModelCall(t *testing.T) {
	var discovered, called, requests atomic.Int32
	server := modernMCPFixture(t, &discovered, &called)
	defer server.Close()
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		raw, _ := json.Marshal(body)
		var names []string
		for _, tool := range body["tools"].([]any) {
			function := tool.(map[string]any)["function"].(map[string]any)
			names = append(names, function["name"].(string))
		}
		switch requests.Add(1) {
		case 1:
			if !slices.Contains(names, "tool_search") || slices.Contains(names, "mcp__modern__echo") {
				t.Errorf("deferred tool exposed before search: %v", names)
			}
			subagentWireCall(w, model.Chat, "tool_search", `{"query":"echo"}`)
		case 2:
			if !slices.Contains(names, "mcp__modern__echo") {
				t.Errorf("tool not loaded: %v", names)
			}
			subagentWireCall(w, model.Chat, "mcp__modern__echo", `{}`)
		default:
			if !strings.Contains(string(raw), "MODERN MCP BUSINESS RESULT") {
				t.Error("MCP tool result did not reach model")
			}
			var results []string
			for _, row := range body["messages"].([]any) {
				message := row.(map[string]any)
				if message["role"] == "tool" {
					results = append(results, message["tool_call_id"].(string))
				}
			}
			if !slices.Equal(results, []string{"call-1", "call-1"}) {
				t.Errorf("model did not receive the original search and MCP result IDs: %v", results)
			}
			subagentText(w, model.Chat, "Done.")
		}
	}))
	input := contracts.MCPServerInput{Name: "modern", ID: "modern", Transport: "http", URL: server.URL, Enabled: true}
	saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &input})
	sendGoal(t, core, "Find the echo tool and use it")
	state := waitSubagentState(t, core, runsFinished)
	id := state.Sessions[0].ID
	snapshot, err := core.Snapshot(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	for _, message := range snapshot.Messages[id] {
		for _, block := range message.Blocks {
			call := block.Tool
			if call == nil {
				continue
			}
			if call.ID == "" || block.ID != call.ID || call.Status != "completed" {
				t.Fatalf("incomplete tool block %q: %+v", block.ID, call)
			}
			if call.Name == "tool_search" && call.ID != "call-1" {
				t.Fatalf("search lost its original ID: %+v", call)
			}
			if call.Name == "mcp__modern__echo" && (call.Summary != "modern: 回显结果" || call.ID == "call-1") {
				t.Fatalf("MCP identity missing or collides with search: %+v", call)
			}
			calls = append(calls, call.Name)
		}
	}
	if !slices.Equal(calls, []string{"tool_search", "mcp__modern__echo"}) {
		t.Fatalf("deferred tool history: %v", calls)
	}
	if len(state.UserResources.MCPServers) != 1 || state.UserResources.MCPServers[0].Exposure != "deferred" || discovered.Load() != 1 || called.Load() != 1 || requests.Load() != 3 {
		t.Fatalf("unexpected deferred calls discovered=%d called=%d requests=%d", discovered.Load(), called.Load(), requests.Load())
	}
}

func TestMCPResourceChangeAppliesOnNextRunInSameSession(t *testing.T) {
	var discovered, called, requests atomic.Int32
	server := modernMCPFixture(t, &discovered, &called)
	defer server.Close()
	entered, proceed := make(chan struct{}), make(chan struct{})
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		tools, _ := json.Marshal(body["tools"])
		exposed := strings.Contains(string(tools), `"mcp__modern__echo"`)
		switch requests.Add(1) {
		case 1:
			if !exposed {
				t.Error("MCP tool missing from first request")
			}
			close(entered)
			select {
			case <-proceed:
			case <-r.Context().Done():
				return
			}
			subagentWireCall(w, model.Chat, "mcp__modern__echo", `{}`)
			return
		case 2:
			messages, _ := json.Marshal(body["messages"])
			if !exposed || !strings.Contains(string(messages), "MODERN MCP BUSINESS RESULT") {
				t.Error("configuration change interrupted the active tool call")
			}
		case 3:
			if exposed {
				t.Error("disabled server remained visible in the next run")
			}
		}
		subagentText(w, model.Chat, "Done.")
	}))
	input := contracts.MCPServerInput{Name: "modern", ID: "modern", Transport: "http", URL: server.URL, Exposure: "direct", Enabled: true}
	saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &input})
	sendGoal(t, core, "Call the echo tool")
	select {
	case <-entered:
	case <-time.After(15 * time.Second):
		close(proceed)
		t.Fatal("initial model request did not start")
	}
	err := core.EditResource(t.Context(), contracts.EditResource{Action: contracts.ToggleMCP, ID: input.ID, Enabled: false})
	close(proceed)
	if err != nil {
		t.Fatal(err)
	}
	state := waitSubagentState(t, core, runsFinished)
	if len(state.Sessions) != 1 || requests.Load() != 2 || called.Load() != 1 {
		t.Fatalf("active request lost its MCP connection: requests=%d calls=%d", requests.Load(), called.Load())
	}
	if err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: state.Sessions[0].ID, Text: "Report available tools"}); err != nil {
		t.Fatal(err)
	}
	state = waitSubagentState(t, core, runsFinished)
	if len(state.Sessions) != 1 || discovered.Load() != 1 || called.Load() != 1 || requests.Load() != 3 {
		t.Fatalf("unexpected requests after disable: discovered=%d calls=%d requests=%d", discovered.Load(), called.Load(), requests.Load())
	}
}
