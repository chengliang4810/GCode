package engine

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
)

func TestHookRuntimeCompactionConnectsModernMCP(t *testing.T) {
	var discovered, called atomic.Int32
	server := modernMCPFixture(t, &discovered, &called)
	defer server.Close()
	core, _ := resourceCore(t)
	if err := core.Execute(context.Background(), contracts.Command{Kind: "session.create"}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	session := state.Sessions[0]
	session.CWD = t.TempDir()
	config, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"remote": map[string]any{"url": server.URL, "exposure": "direct"}}})
	writeResourceFile(t, core.storage.ConfigDirectory(), "mcp.json", string(config))
	_, tools, cleanup, err := core.compactHookResources(context.Background(), session, core.storage.ConfigDirectory(), nil)
	defer cleanup()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range tools {
		if tool.Definition().Name != "mcp__remote__echo" {
			continue
		}
		found = true
		output, err := tool.Execute(context.Background(), session.CWD, json.RawMessage(`{}`))
		if err != nil || !strings.Contains(output.Text, "MODERN MCP BUSINESS RESULT") {
			t.Fatalf("compaction MCP tool failed: %+v %v", output, err)
		}
	}
	if !found || discovered.Load() != 1 || called.Load() != 1 {
		t.Fatalf("compaction skipped modern connection: found=%v discovery=%d calls=%d", found, discovered.Load(), called.Load())
	}
}
