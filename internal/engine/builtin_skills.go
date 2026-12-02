package engine

import (
	"embed"
	"fmt"

	"gcode/internal/plugins"
)

//go:embed builtin_skills/*/SKILL.md
var builtinSkillFiles embed.FS

var builtinSkillNames = []string{"skill-creator", "plugin-creator", "agent-creator", "team-creator"}

func isProtectedBuiltinSkillName(name string) bool {
	return name == "team-creator"
}

func (r *runtimeResources) loadBuiltinSkills() error {
	for _, name := range builtinSkillNames {
		source := "builtin_skills/" + name + "/SKILL.md"
		data, err := builtinSkillFiles.ReadFile(source)
		if err != nil {
			return err
		}
		component, err := plugins.ParseMarkdownText(string(data), source)
		if err != nil {
			return fmt.Errorf("load built-in skill %s: %w", name, err)
		}
		component.Path = ""
		r.skills[name] = runtimeSkill{name: name, component: component}
	}
	return nil
}
