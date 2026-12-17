package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gcode/internal/mcp"
)

// mcpServerCatalog persists user MCP servers as the conventional
// "mcpServers" object: each key is the server name and each value is that
// server's configuration. Slice order is kept on write, the object key is
// authoritative on read, and the GCode-only id/disabled fields travel with
// the entry so standard clients can ignore them.
type mcpServerCatalog []mcp.Config

type persistedMCPServer struct {
	ID       string            `json:"id,omitempty"`
	Type     string            `json:"type,omitempty"`
	Command  string            `json:"command,omitempty"`
	Args     []string          `json:"args,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	URL      string            `json:"url,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
	Disabled bool              `json:"disabled,omitempty"`
}

func mcpServerTransport(config mcp.Config) string {
	if config.Transport != "" {
		return config.Transport
	}
	if config.Command != "" {
		return "stdio"
	}
	return "http"
}

func (catalog mcpServerCatalog) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	seen := map[string]bool{}
	for i, config := range catalog {
		name := strings.TrimSpace(config.Name)
		if name == "" {
			return nil, errors.New("MCP server name is required")
		}
		if seen[name] {
			return nil, fmt.Errorf("duplicate MCP server name %q", name)
		}
		seen[name] = true
		server := persistedMCPServer{
			ID:       config.ID,
			Type:     mcpServerTransport(config),
			Command:  config.Command,
			Args:     config.Args,
			Env:      config.Env,
			URL:      config.URL,
			Headers:  config.Headers,
			Disabled: config.Disabled,
		}
		// The object key already identifies the server when id matches name.
		if server.ID == name {
			server.ID = ""
		}
		key, err := json.Marshal(name)
		if err != nil {
			return nil, err
		}
		value, err := json.Marshal(server)
		if err != nil {
			return nil, err
		}
		if i > 0 {
			out.WriteByte(',')
		}
		out.Write(key)
		out.WriteByte(':')
		out.Write(value)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

func (catalog *mcpServerCatalog) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		*catalog = nil
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return errors.New("mcpServers must be an object keyed by server name")
	}
	var servers mcpServerCatalog
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		name, ok := token.(string)
		if !ok || strings.TrimSpace(name) == "" {
			return errors.New("mcpServers keys must be server names")
		}
		name = strings.TrimSpace(name)
		var server persistedMCPServer
		if err := decoder.Decode(&server); err != nil {
			return err
		}
		config := mcp.Config{
			ID:        server.ID,
			Name:      name,
			Transport: server.Type,
			Command:   server.Command,
			Args:      server.Args,
			Env:       server.Env,
			URL:       server.URL,
			Headers:   server.Headers,
			Disabled:  server.Disabled,
		}
		if config.ID == "" {
			config.ID = name
		}
		if config.Transport == "" {
			config.Transport = mcpServerTransport(config)
		}
		servers = append(servers, config)
	}
	if _, err := decoder.Token(); err != nil {
		return err
	}
	*catalog = servers
	return nil
}
