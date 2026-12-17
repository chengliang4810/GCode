package engine

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMCPServersPersistAsNamedObject(t *testing.T) {
	catalog := userResourceCatalog{MCP: mcpServerCatalog{
		{ID: "local", Name: "local", Command: "node", Args: []string{"server.js"}, Env: map[string]string{"TOKEN": "secret"}, Disabled: true},
		{ID: "remote-1", Name: "remote", URL: "https://example.test/mcp", Transport: "http"},
	}}
	data, err := json.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["mcp"]; ok {
		t.Fatal("catalog still serializes the legacy mcp field")
	}
	var servers map[string]persistedMCPServer
	if err := json.Unmarshal(fields["mcpServers"], &servers); err != nil {
		t.Fatal(err)
	}
	if len(servers) != 2 {
		t.Fatalf("mcpServers entries = %d, want 2", len(servers))
	}
	local := servers["local"]
	if local.Command != "node" || local.Type != "stdio" || !local.Disabled || len(local.Args) != 1 || local.Env["TOKEN"] != "secret" {
		t.Fatalf("stdio entry lost fields: %+v", local)
	}
	remote := servers["remote"]
	if remote.URL != "https://example.test/mcp" || remote.Type != "http" || remote.ID != "remote-1" {
		t.Fatalf("http entry lost fields: %+v", remote)
	}
	if strings.Index(string(data), `"local"`) > strings.Index(string(data), `"remote"`) {
		t.Fatalf("catalog did not keep entry order: %s", data)
	}
	var round userResourceCatalog
	if err := json.Unmarshal(data, &round); err != nil {
		t.Fatal(err)
	}
	if len(round.MCP) != 2 || round.MCP[0].Name != "local" || round.MCP[1].Name != "remote" {
		t.Fatalf("round trip changed names or order: %+v", round.MCP)
	}
	if round.MCP[0].Transport != "stdio" || !round.MCP[0].Disabled || round.MCP[1].ID != "remote-1" {
		t.Fatalf("round trip changed configuration: %+v", round.MCP)
	}
}

func TestMCPServersReadStandardObject(t *testing.T) {
	raw := []byte(`{"mcpServers":{"argus":{"command":"C:/Program Files/Argus/argus.exe","args":["--mcp"]}}}`)
	var catalog userResourceCatalog
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.MCP) != 1 {
		t.Fatalf("servers = %d, want 1", len(catalog.MCP))
	}
	server := catalog.MCP[0]
	if server.Name != "argus" || server.ID != "argus" || server.Transport != "stdio" {
		t.Fatalf("standard entry was not read back: %+v", server)
	}
	if server.Command != "C:/Program Files/Argus/argus.exe" || len(server.Args) != 1 || server.Args[0] != "--mcp" {
		t.Fatalf("standard entry lost command fields: %+v", server)
	}
}

func TestMCPServersAcceptNull(t *testing.T) {
	var catalog userResourceCatalog
	if err := json.Unmarshal([]byte(`{"mcpServers":null}`), &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.MCP) != 0 {
		t.Fatalf("null mcpServers produced %d servers", len(catalog.MCP))
	}
}
