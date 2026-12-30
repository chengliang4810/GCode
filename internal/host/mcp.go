package host

import (
	"context"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/mcp"
	"gcode/internal/model"
)

func (e *Host) loadMCPTools(ctx context.Context, root string, session contracts.Session, environment map[string]string) ([]agent.Tool, []string, error) {
	settings, err := mcp.ReadSettings(root, session.CWD)
	if err != nil {
		e.mcpSessions.Release(session.ID)
		return nil, []string{err.Error()}, nil
	}
	for i, config := range settings.Servers {
		settings.Servers[i] = config.WithEnvironment(environment)
	}
	discovered, warnings, err := e.mcpSessions.Tools(ctx, session.ID, session.CWD, settings.Servers)
	if err == nil && session.SideChat && !session.ManagedExecution() && len(discovered) > 0 {
		e.mu.Lock()
		var prefix []model.Tool
		if transcript := e.journal.Transcripts[session.ID]; transcript != nil {
			prefix = transcript.Prompt.Tools
		}
		e.mu.Unlock()
		e.mcpSessions.RestoreDiscovery(session.ID, prefix)
	}
	tools := make([]agent.Tool, len(discovered))
	for i, tool := range discovered {
		tools[i] = tool
	}
	return tools, append(settings.Warnings, warnings...), err
}
