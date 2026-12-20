package remote

import (
	"encoding/json"
	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPairedProjectResourcesLifecycle(t *testing.T) {
	host := newCommandHost(t)
	devices, token := testPairedDevices(t, hostauth.Admin)
	admin := startCommandHost(t, Server{Core: host.core, Devices: devices}, host.core, host.clock, token).client
	ctx := t.Context()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".gcode", "prompts"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gcode", "prompts", "review.md"), []byte("---\ndescription: Local review\n---\nPROJECT_CONTENT $1"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := admin.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: dir}}); err != nil {
		t.Fatal(err)
	}
	snapshot := func() contracts.Snapshot {
		s, err := admin.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	id := snapshot().Projects[0].ID
	trust := contracts.EditResource{Action: contracts.ToggleMCPProject, ProjectID: id, Path: dir, Enabled: true}
	if err := host.client.EditResource(ctx, trust); err == nil {
		t.Fatal("scope control gained admin capability")
	}
	if err := admin.EditResource(ctx, trust); err != nil {
		t.Fatal(err)
	}
	resolve := func() {
		if err := admin.RefreshResources(ctx, contracts.RefreshResources{Action: contracts.ListResources, ProjectID: id}); err != nil {
			t.Fatal(err)
		}
	}
	resolve()
	path := snapshot().UserResources.MCPProjectPath
	if path == "" {
		t.Fatal("missing trusted project path")
	}
	input := contracts.MCPServerInput{ID: "docs", Name: "docs", Command: "example", Enabled: true, Transport: "stdio", Env: map[string]string{"TOKEN": "private-marker"}}
	if err := admin.EditResource(ctx, contracts.EditResource{Action: contracts.SaveMCP, ProjectID: id, Path: path, Resource: &contracts.ResourceInput{MCP: &input}}); err != nil {
		t.Fatal(err)
	}
	resolve()
	s := snapshot()
	if len(s.UserResources.Commands) != 1 || len(s.UserResources.ProjectMCPServers) != 1 || len(s.UserResources.ProjectMCPServers[0].EnvKeys) != 1 {
		t.Fatalf("incomplete project resources %+v", s.UserResources)
	}
	encoded, err := json.Marshal(s)
	if err != nil || strings.Contains(string(encoded), "private-marker") || strings.Contains(string(encoded), "PROJECT_CONTENT") {
		t.Fatal("snapshot exposed project credentials or template body")
	}
	trust.Enabled = false
	if err := admin.EditResource(ctx, trust); err != nil {
		t.Fatal(err)
	}
	if len(snapshot().UserResources.ProjectMCPServers) != 0 {
		t.Fatal("revoked project remained in remote snapshot")
	}
}
