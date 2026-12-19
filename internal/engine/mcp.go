package engine

import (
	"context"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/mcp"
)

func (e *Engine) loadMCPTools(ctx context.Context, root string, session contracts.Session, environment map[string]string) ([]agent.Tool, []string, error) {
	settings, err := mcp.ReadSettings(root, session.CWD)
	if err != nil {
		e.mcpSessions.Release(session.ID)
		return nil, []string{err.Error()}, nil
	}
	for i, config := range settings.Servers {
		settings.Servers[i] = config.WithEnvironment(environment)
	}
	discovered, warnings, err := e.mcpSessions.Tools(ctx, session.ID, session.CWD, settings.Servers)
	tools := make([]agent.Tool, len(discovered))
	for i, tool := range discovered {
		tools[i] = tool
	}
	return tools, append(settings.Warnings, warnings...), err
}
