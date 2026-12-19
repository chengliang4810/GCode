package session

import (
	"fmt"
	"strings"

	"gcode/internal/agent"
	"gcode/internal/model"
)

// The namespace is stable across providers; protocol filtering never renames it.
func FilterMCPTools(tools []agent.Tool, protocol model.Protocol) ([]agent.Tool, []string) {
	filtered := make([]agent.Tool, 0, len(tools))
	var warnings []string
	for _, tool := range tools {
		name := tool.Definition().Name
		if warning := MCPWarning(name, protocol); warning != "" {
			warnings = append(warnings, warning)
			continue
		}
		filtered = append(filtered, tool)
	}
	return filtered, warnings
}

func MCPWarning(name string, protocol model.Protocol) string {
	limit := 128
	if protocol == model.Chat {
		limit = 64
	}
	if strings.HasPrefix(name, "mcp__") && len(name) > limit {
		return fmt.Sprintf("MCP tool %q skipped for %s: qualified name has %d characters, limit %d; other server tools remain available.", name, protocol, len(name), limit)
	}
	return ""
}
