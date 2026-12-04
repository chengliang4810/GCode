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

func (r *runtimeResources) addMarkdownAgent(c plugins.MarkdownComponent, source ...contracts.SubagentProfileSource) {
	profile := markdownAgentProfile(c, source...)
	if profile.ModelError != "" {
		r.warnings = append(r.warnings, c.Name+": "+profile.ModelError)
	}
	r.profiles = append(r.profiles, profile)
}
