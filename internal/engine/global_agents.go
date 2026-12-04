package engine

import (
	"path/filepath"

	"gcode/internal/contracts"
	"gcode/internal/plugins"
)

func globalAgentsDirectory(configRoot string) string {
	if configRoot == "" {
		return ""
	}
	return filepath.Join(configRoot, "agents")
}

func discoverGlobalAgents(configRoot string) ([]contracts.GlobalResource, error) {
	return discoverGlobalMarkdownResources(globalAgentsDirectory(configRoot), "agents")
}

func (r *runtimeResources) addMarkdownAgent(c plugins.MarkdownComponent) {
	r.profiles = append(r.profiles, markdownAgentProfile(c))
}
