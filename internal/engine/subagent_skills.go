package engine

import (
	"fmt"
	"log"
	"path/filepath"
	"strings"

	"gcode/internal/contracts"
)

const maxSubagentPreloadSkills = 32

func (e *Engine) preloadedSubagentSkills(r runtimeResources, session contracts.Session, profile contracts.SubagentProfile) string {
	var out strings.Builder
	requested, loaded := map[string]bool{}, map[string]bool{}
	for _, name := range profile.Skills {
		name = strings.TrimSpace(name)
		if name == "" || requested[name] {
			continue
		}
		if len(requested) == maxSubagentPreloadSkills {
			break
		}
		requested[name] = true
		skill, ok := r.skills[name]
		if !ok && profile.PluginComponentID != "" {
			if namespace, _, scoped := strings.Cut(profile.ID, ":"); scoped {
				skill, ok = r.skills[namespace+":"+name]
			}
		}
		if !ok || skill.component.Metadata.DisableModelInvocation || !e.pluginComponentAvailable(skill.componentID) {
			log.Printf("subagent %q: preload skill %q is unavailable", profile.ID, name)
			continue
		}
		if loaded[skill.name] {
			continue
		}
		text, err := r.renderSkillText(skill, skill.component.Content, session.CWD, session.ID)
		if err != nil {
			log.Printf("subagent %q: preload skill %q: %v", profile.ID, name, err)
			continue
		}
		if out.Len() == 0 {
			out.WriteString("\n\nPreloaded skills. Apply them where relevant to the assigned task and project instructions.")
		}
		loaded[skill.name] = true
		fmt.Fprintf(&out, "\n\nSkill %s\n", skill.name)
		if skill.component.Path != "" {
			fmt.Fprintf(&out, "Base directory: %s\n", filepath.Dir(skill.component.Path))
		}
		out.WriteString("\n" + text)
	}
	return out.String()
}
