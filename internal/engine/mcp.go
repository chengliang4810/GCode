package engine

import (
	"context"
	"fmt"
	"strings"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/mcp"
	"gcode/internal/model"
)

func (e *Engine) loadMCPTools(ctx context.Context, root string, session contracts.Session, environment map[string]string) ([]agent.Tool, []string, error) {
	settings, err := mcp.ReadSettings(root, session.CWD)
	if err != nil {
		e.mcpSessions.Release(session.ID)
		return nil, []string{err.Error()}, nil
	}
	for i, config := range settings.Servers {
		settings.Servers[i] = mcpProcessEnvironment(config, environment)
	}
	discovered, warnings, err := e.mcpSessions.Tools(ctx, session.ID, session.CWD, settings.Servers)
	tools := make([]agent.Tool, len(discovered))
	for i, tool := range discovered {
		tools[i] = tool
	}
	return tools, append(settings.Warnings, warnings...), err
}

// The namespace is stable across providers; protocol filtering never renames it.
func filterMCPToolsForProtocol(tools []agent.Tool, protocol model.Protocol) ([]agent.Tool, []string) {
	filtered := make([]agent.Tool, 0, len(tools))
	var warnings []string
	for _, tool := range tools {
		name := tool.Definition().Name
		if warning := mcpToolProtocolWarning(name, protocol); warning != "" {
			warnings = append(warnings, warning)
			continue
		}
		filtered = append(filtered, tool)
	}
	return filtered, warnings
}

func mcpToolProtocolWarning(name string, protocol model.Protocol) string {
	limit := 128
	if protocol == model.Chat {
		limit = 64
	}
	if strings.HasPrefix(name, "mcp__") && len(name) > limit {
		return fmt.Sprintf("MCP tool %q skipped for %s: qualified name has %d characters, limit %d; other server tools remain available.", name, protocol, len(name), limit)
	}
	return ""
}
