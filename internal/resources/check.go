package resources

import (
	"context"
	"errors"
	"reflect"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/mcp"
)

type Check struct {
	config  mcp.Config
	project string
	started time.Time
}

func (s Servers) lookup(state *contracts.UserResourceState, id, project string) (*mcp.Config, *contracts.MCPTestResult) {
	configs, servers := s.MCP.Servers, state.MCPServers
	if project != "" {
		if project != s.Project.ProjectPath() {
			return nil, nil
		}
		configs, servers = s.Project.Servers, state.ProjectMCPServers
	}
	for i, config := range configs {
		if config.ID == id && i < len(servers) && servers[i].ID == id {
			return &configs[i], &servers[i].Test
		}
	}
	return nil, nil
}

func (s Servers) BeginCheck(state *contracts.UserResourceState, id, project string, now time.Time) (Check, error) {
	config, test := s.lookup(state, id, project)
	if config == nil {
		return Check{}, errors.New("MCP server not found")
	}
	if test.State == "testing" {
		return Check{}, errors.New("MCP server test is already running")
	}
	*test = contracts.MCPTestResult{State: "testing", TestedAt: now}
	return Check{config: config.Clone(), project: project, started: now}, nil
}

func (c Check) Run(ctx context.Context, root string, environment map[string]string) (contracts.MCPTestResult, error) {
	if c.project != "" {
		root = c.project
	}
	config := c.config.WithEnvironment(environment)
	config.Disabled = false
	client, err := mcp.ConnectServer(ctx, config, root)
	if err != nil {
		return contracts.MCPTestResult{}, err
	}
	defer client.Close()
	tools, err := client.Tools(ctx)
	if err != nil {
		return contracts.MCPTestResult{}, err
	}
	if len(tools) > 1000 {
		return contracts.MCPTestResult{}, errors.New("MCP test tool list exceeds 1000 tools")
	}
	result := contracts.MCPTestResult{State: "ready", TestedAt: time.Now()}
	for _, tool := range tools {
		d := tool.Definition()
		result.Tools = append(result.Tools, contracts.MCPToolSummary{
			Name: redactMCPError(d.Name, c.config), Description: redactMCPError(d.Description, c.config),
		})
	}
	return result, nil
}

func (c Check) Finish(servers Servers, state *contracts.UserResourceState, result contracts.MCPTestResult, err error) bool {
	config, current := servers.lookup(state, c.config.ID, c.project)
	if current == nil || current.State != "testing" || !current.TestedAt.Equal(c.started) || !reflect.DeepEqual(*config, c.config) {
		return false
	}
	if err != nil {
		result = contracts.MCPTestResult{State: "error", Error: redactMCPError(err.Error(), c.config), TestedAt: time.Now()}
	}
	*current = result
	return true
}

func redactMCPError(message string, config mcp.Config) string {
	message = mcp.SanitizeText(message, config)
	if len(message) > 4096 {
		message = message[:4096] + "…"
	}
	return message
}
