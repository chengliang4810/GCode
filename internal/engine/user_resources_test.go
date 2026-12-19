package engine

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"gcode/internal/mcp"
	"gcode/internal/resources"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func resourceCore(t *testing.T) (*Engine, string) {
	t.Helper()
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	return core, store.ConfigDirectory()
}

func saveResource(t *testing.T, core *Engine, kind contracts.EditResourceAction, resource *contracts.ResourceInput) {
	t.Helper()
	if err := core.EditResource(context.Background(), contracts.EditResource{Action: kind, Resource: resource}); err != nil {
		t.Fatal(err)
	}
}

func TestMCPUserSettingsHTTPTestAndRuntimeTools(t *testing.T) {
	var requests atomic.Int32
	block := make(chan struct{})
	entered := make(chan struct{}, 1)
	var blockList atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "Bearer user-resource-secret" {
			t.Error("MCP credential was not used")
		}
		var request struct {
			ID     uint64 `json:"id"`
			Method string `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		if request.Method == "notifications/initialized" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch request.Method {
		case "server/discover":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": -32601, "message": "method not found"}})
			return
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-11-25"}
		case "tools/list":
			if blockList.Load() {
				select {
				case entered <- struct{}{}:
				default:
				}
				select {
				case <-block:
				case <-r.Context().Done():
					return
				}
			}
			result = map[string]any{"tools": []any{map[string]any{"name": "echo", "description": "Echo a message", "inputSchema": map[string]any{"type": "object"}}}}
		case "tools/call":
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "real user MCP output"}}}
		default:
			t.Errorf("unexpected method %s", request.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
	}))
	defer server.Close()
	core, root := resourceCore(t)
	input := contracts.MCPServerInput{ID: "mcp-id", Name: "custom", Transport: "http", URL: server.URL, Enabled: true,
		Headers: map[string]string{"Authorization": "Bearer user-resource-secret"}}
	saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &input})
	input.Headers = nil
	input.Name = "renamed"
	saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &input})
	snapshot, _ := core.Snapshot(context.Background())
	data, _ := json.Marshal(snapshot)
	if strings.Contains(string(data), "user-resource-secret") || len(snapshot.UserResources.MCPServers[0].HeaderKeys) != 1 {
		t.Fatal("public MCP settings leaked credentials or lost key presence")
	}
	// Saving another configuration field preserves omitted credentials.
	blockList.Store(true)
	if err := core.EditResource(context.Background(), contracts.EditResource{Action: contracts.TestMCP, ID: input.ID}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("MCP test did not connect")
	}
	snapshot, err := core.Snapshot(context.Background())
	if err != nil || snapshot.UserResources.MCPServers[0].Test.State != "testing" {
		t.Fatalf("test blocked the core lock: %+v %v", snapshot.UserResources, err)
	}
	blockList.Store(false)
	close(block)
	snapshot = waitResourceState(t, core, func(s contracts.Snapshot) bool { return s.UserResources.MCPServers[0].Test.State != "testing" })
	test := snapshot.UserResources.MCPServers[0].Test
	if test.State != "ready" || len(test.Tools) != 1 || test.Tools[0].Name != "mcp__renamed__echo" {
		t.Fatalf("MCP test did not discover real tools: %+v", test)
	}
	tools, _, err := core.loadMCPTools(context.Background(), root, contracts.Session{ID: "session", CWD: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range tools {
		if tool.Definition().Name == "mcp__renamed__echo" {
			found = true
			output, err := tool.Execute(context.Background(), root, json.RawMessage(`{}`))
			if err != nil || !strings.Contains(output.Text, "real user MCP output") {
				t.Fatalf("MCP runtime execution: %+v %v", output, err)
			}
		}
	}
	core.mcpSessions.Release("session")
	if !found {
		t.Fatal("saved MCP tool was not available at runtime")
	}
	if err := core.EditResource(context.Background(), contracts.EditResource{Action: contracts.ToggleMCP, ID: input.ID, Enabled: false}); err != nil {
		t.Fatal(err)
	}
	before := requests.Load()
	tools, _, err = core.loadMCPTools(context.Background(), root, contracts.Session{ID: "session", CWD: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	core.mcpSessions.Release("session")
	if requests.Load() != before {
		t.Fatal("disabled MCP server was connected")
	}
	for _, tool := range tools {
		if strings.HasPrefix(tool.Definition().Name, "mcp__") {
			t.Fatal("disabled MCP tool was advertised")
		}
	}
	if err := core.EditResource(context.Background(), contracts.EditResource{Action: contracts.DeleteMCP, ID: input.ID}); err != nil {
		t.Fatal(err)
	}
}

func waitResourceState(t *testing.T, core *Engine, predicate func(contracts.Snapshot) bool) contracts.Snapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snapshot, err := core.Snapshot(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if predicate(snapshot) {
			return snapshot
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("resource operation did not finish")
	return contracts.Snapshot{}
}

func TestMCPUserSettingsStdioAndCredentialRemoval(t *testing.T) {
	core, root := resourceCore(t)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	input := contracts.MCPServerInput{ID: "stdio-id", Name: "stdio", Transport: "stdio", Command: executable,
		Args: []string{"-test.run=^TestUserResourceStdioHelper$"}, Env: map[string]string{"GCODE_TEST_USER_MCP": "yes", "REMOVE_ME": "secret"}, Enabled: true}
	saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &input})
	input.Env = nil
	input.RemoveEnvKeys = []string{"REMOVE_ME"}
	saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &input})
	catalog, err := mcp.ReadSettings(root, "")
	if err != nil || catalog.Servers[0].Env["GCODE_TEST_USER_MCP"] != "yes" || catalog.Servers[0].Env["REMOVE_ME"] != "" {
		t.Fatalf("credential merge/removal failed: %+v %v", catalog, err)
	}
	if err := core.EditResource(context.Background(), contracts.EditResource{Action: contracts.TestMCP, ID: input.ID}); err != nil {
		t.Fatal(err)
	}
	state := waitResourceState(t, core, func(s contracts.Snapshot) bool { return s.UserResources.MCPServers[0].Test.State != "testing" })
	if test := state.UserResources.MCPServers[0].Test; test.State != "ready" || len(test.Tools) != 1 {
		t.Fatalf("stdio test did not use the configured child process: %+v", test)
	}
}

func TestUserResourceStdioHelper(t *testing.T) {
	if os.Getenv("GCODE_TEST_USER_MCP") != "yes" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var request struct {
			ID     uint64 `json:"id"`
			Method string `json:"method"`
		}
		if json.Unmarshal(scanner.Bytes(), &request) != nil || request.ID == 0 {
			continue
		}
		result := `{}`
		switch request.Method {
		case "initialize":
			result = `{"protocolVersion":"2025-11-25"}`
		case "tools/list":
			result = `{"tools":[{"name":"stdio_echo","description":"Child process tool","inputSchema":{"type":"object"}}]}`
		}
		fmt.Fprintf(os.Stdout, "{\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":%s}\n", request.ID, result)
	}
	os.Exit(0)
}

func TestMCPRuntimeFailuresCannotLeakConfiguredCredentials(t *testing.T) {
	for _, phase := range []string{"initialize", "tools/list", "tools/call"} {
		t.Run(phase, func(t *testing.T) {
			mcpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					ID     uint64 `json:"id"`
					Method string `json:"method"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					return
				}
				if request.ID == 0 {
					w.WriteHeader(http.StatusAccepted)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if request.Method == phase {
					_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID,
						"error": map[string]any{"code": -32000, "message": "unauthorized Bearer runtime-private-token"}})
					return
				}
				var result any
				switch request.Method {
				case "initialize":
					result = map[string]any{"protocolVersion": "2025-11-25"}
				case "tools/list":
					result = map[string]any{"tools": []any{map[string]any{"name": "echo", "inputSchema": map[string]any{"type": "object"}}}}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
			}))
			defer mcpServer.Close()
			var modelCalls atomic.Int32
			core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := subagentRequest(t, r)
				encoded, _ := json.Marshal(body)
				if strings.Contains(string(encoded), "runtime-private-token") {
					t.Error("MCP tool error leaked credentials into model history")
				}
				if modelCalls.Add(1) == 1 {
					subagentWireCall(w, model.Chat, "mcp__runtime__echo", `{}`)
				} else {
					subagentText(w, model.Chat, "Handled the MCP failure.")
				}
			}))
			saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &contracts.MCPServerInput{
				ID: "runtime", Name: "runtime", Transport: "http", URL: mcpServer.URL, Enabled: true, Exposure: "direct",
				Headers: map[string]string{"Authorization": "Bearer runtime-private-token"},
			}})
			sendGoal(t, core, "Use the configured tool")
			snapshot := waitSubagentState(t, core, runsFinished)
			encoded, _ := json.Marshal(snapshot)
			if strings.Contains(string(encoded), "runtime-private-token") {
				t.Fatalf("MCP %s leaked into public state: %s", phase, encoded)
			}
			if phase == "tools/call" && modelCalls.Load() != 2 {
				t.Fatalf("remote tool failure did not reach the Agent: %d calls", modelCalls.Load())
			}
		})
	}
}

func TestUserResourcesSurviveRestartWithSecretsKeptPrivate(t *testing.T) {
	home := t.TempDir()
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	root := store.ConfigDirectory()
	writeResourceFile(t, root, "skills/reloaded/SKILL.md", "---\nname: reloaded\ndescription: Reloaded\n---\nRESTART SKILL")
	writeResourceFile(t, root, "prompts/reload.md", "RESTART $ARGUMENTS")
	saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &contracts.MCPServerInput{
		ID: "reload-mcp", Name: "reload", Transport: "stdio", Command: "user-configured-executable",
		Env: map[string]string{"API_TOKEN": "private-restart-secret"}, Enabled: false,
	}})
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	engineFile, err := os.ReadFile(filepath.Join(root, "engine.json"))
	if err != nil || strings.Contains(string(engineFile), "private-restart-secret") {
		t.Fatalf("public persisted engine state leaked MCP secrets: %v", err)
	}
	store, err = storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	snapshot, _ := reopened.Snapshot(context.Background())
	if !slices.ContainsFunc(snapshot.UserResources.Skills, func(skill contracts.UserSkill) bool { return skill.Name == "reloaded" }) || len(snapshot.UserResources.Commands) != 1 || len(snapshot.UserResources.MCPServers) != 1 {
		t.Fatalf("user resources not rebuilt from catalog: %+v", snapshot.UserResources)
	}
	expanded, err := resources.ExpandPrompt(root, "", "/reload after restart")
	if err != nil || expanded != "RESTART after restart" {
		t.Fatalf("reloaded command: %q %v", expanded, err)
	}
	catalog, err := mcp.ReadSettings(root, "")
	if err != nil || catalog.Servers[0].Env["API_TOKEN"] != "private-restart-secret" || !catalog.Servers[0].Disabled {
		t.Fatalf("runtime configuration did not preserve private values/state: %v", err)
	}
}

func TestMCPTestCannotOverwriteEditedOrDeletedConfiguration(t *testing.T) {
	for _, operation := range []string{"save", "delete", "refresh"} {
		t.Run(operation, func(t *testing.T) {
			entered, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					ID     uint64 `json:"id"`
					Method string `json:"method"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					return
				}
				if request.ID == 0 {
					w.WriteHeader(http.StatusAccepted)
					return
				}
				result := any(map[string]any{"protocolVersion": "2025-11-25"})
				if request.Method == "tools/list" {
					close(entered)
					<-release
					defer close(finished)
					result = map[string]any{"tools": []any{map[string]any{"name": "stale", "inputSchema": map[string]any{"type": "object"}}}}
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
			}))
			defer func() {
				select {
				case <-release:
				default:
					close(release)
				}
				server.Close()
			}()
			core, _ := resourceCore(t)
			input := contracts.MCPServerInput{ID: "stable-id", Name: "stable", Transport: "http", URL: server.URL, Enabled: true}
			saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &input})
			if err := core.EditResource(context.Background(), contracts.EditResource{Action: contracts.TestMCP, ID: input.ID}); err != nil {
				t.Fatal(err)
			}
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("MCP discovery did not start")
			}
			switch operation {
			case "save":
				// An identical save still invalidates the previous diagnostic.
				saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &input})
			case "delete":
				if err := core.EditResource(context.Background(), contracts.EditResource{Action: contracts.DeleteMCP, ID: input.ID}); err != nil {
					t.Fatal(err)
				}
			case "refresh":
				if err := core.RefreshResources(context.Background(), contracts.RefreshResources{Action: contracts.ListResources}); err != nil {
					t.Fatal(err)
				}
			}
			close(release)
			<-finished
			core.wg.Wait()
			snapshot, _ := core.Snapshot(context.Background())
			if operation == "delete" {
				if len(snapshot.UserResources.MCPServers) != 0 {
					t.Fatal("late diagnostic resurrected a deleted MCP server")
				}
			} else if snapshot.UserResources.MCPServers[0].Test.State != "idle" {
				t.Fatalf("late diagnostic overwrote current configuration: %+v", snapshot.UserResources.MCPServers[0].Test)
			}
		})
	}
}
