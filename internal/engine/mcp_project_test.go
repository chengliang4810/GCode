package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/mcp"
)

func TestMCPProjectLifecycleUsesExplicitTrustedWorkspace(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer project-only" {
			t.Error("missing project credentials")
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
		result := map[string]any{"protocolVersion": mcp.LatestHandshakeVersion, "capabilities": map[string]any{"tools": map[string]any{}}}
		if request.Method == "tools/list" {
			result = map[string]any{"tools": []any{map[string]any{"name": "find", "inputSchema": map[string]any{"type": "object"}}}}
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	core, root := resourceCore(t)
	project := t.TempDir()
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: project}}); err != nil {
		t.Fatal(err)
	}
	snapshot := func() contracts.Snapshot {
		t.Helper()
		s, err := core.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	id := snapshot().Projects[0].ID
	saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &contracts.MCPServerInput{ID: "global", Name: "alpha", Transport: "stdio", Command: "global-command", Exposure: "direct", Enabled: true}})
	save := contracts.EditResource{Action: contracts.SaveMCP, Path: project, ProjectID: id, Resource: &contracts.ResourceInput{MCP: &contracts.MCPServerInput{ID: "local", Name: "project", Transport: "http", URL: server.URL, Headers: map[string]string{"Authorization": "Bearer project-only"}, Enabled: true}}}
	if err := core.EditResource(t.Context(), save); err == nil {
		t.Fatal("wrote to an untrusted project")
	}
	trust := contracts.EditResource{Action: contracts.ToggleMCPProject, Path: project, ProjectID: id, Enabled: true}
	if err := core.EditResource(t.Context(), trust); err != nil {
		t.Fatal(err)
	}
	save.Path = snapshot().UserResources.MCPProjectPath
	if save.Path == "" {
		t.Fatal("trust did not grant access to project settings")
	}
	if err := core.EditResource(t.Context(), save); err != nil {
		t.Fatal(err)
	}
	toggle := contracts.EditResource{Action: contracts.ToggleMCP, ID: "global", Path: save.Path, ProjectID: id}
	if err := core.EditResource(t.Context(), toggle); err != nil {
		t.Fatal(err)
	}
	s := snapshot().UserResources
	if len(s.MCPServers) != 1 || !s.MCPServers[0].Enabled || len(s.ProjectMCPServers) != 2 || s.ProjectMCPServers[0].Enabled || !s.ProjectMCPServers[0].Override || !slices.Equal(s.ProjectMCPServers[1].HeaderKeys, []string{"Authorization"}) {
		t.Fatalf("unexpected MCP projection: %+v", s)
	}
	public, err := json.Marshal(s)
	if err != nil || strings.Contains(string(public), "project-only") {
		t.Fatal("secret leaked in snapshots")
	}
	config, err := os.ReadFile(filepath.Join(project, ".gcode", "mcp.json"))
	if err != nil || strings.Contains(string(config), "project-only") || strings.Contains(string(config), "global-command") {
		t.Fatal("credential or global endpoint written to the project")
	}
	if err := core.EditResource(t.Context(), contracts.EditResource{Action: contracts.TestMCP, ID: "local", Path: save.Path, ProjectID: id}); err != nil {
		t.Fatal(err)
	}
	core.wg.Wait()
	if check := snapshot().UserResources.ProjectMCPServers[1].Test; check.State != "ready" || len(check.Tools) != 1 {
		t.Fatalf("project connection failed: %+v", check)
	}
	trust.Enabled = false
	if err := core.EditResource(t.Context(), trust); err != nil {
		t.Fatal(err)
	}
	s = snapshot().UserResources
	if s.MCPProjectPath != "" || len(s.ProjectMCPServers) > 0 {
		t.Fatal("revoked project remained in settings")
	}
	if err := core.EditResource(t.Context(), save); err == nil {
		t.Fatal("stale editor changed a revoked project")
	}
	settings, err := mcp.ReadSettings(root, project)
	if err != nil || len(settings.Servers) != 1 || settings.Servers[0].Disabled {
		t.Fatalf("global server lost after revocation: %+v %v", settings.Servers, err)
	}
}
