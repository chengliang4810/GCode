package engine

import (
	"fmt"
	"strings"

	"gcode/internal/plugins"
)

func (r *runtimeResources) addPluginInstructions(bundle plugins.Bundle, data, sessionID string, values map[string]string, secrets []string, budget *int) {
	for _, instruction := range bundle.Instructions {
		name := redactPluginConfigText(instruction.Name, secrets)
		text, err := expandPluginText(instruction.Content, bundle, data, instruction.Path, sessionID, values, false)
		if err != nil {
			r.warnings = append(r.warnings, name+": "+redactPluginConfigText(err.Error(), secrets))
			continue
		}
		text = strings.TrimSpace(redactPluginConfigText(text, secrets))
		if text == "" {
			continue
		}
		entry := fmt.Sprintf("\n\nPlugin instructions (%s)\n%s", name, text)
		if len(entry) > *budget {
			r.warnings = append(r.warnings, name+": plugin instruction size limit reached")
			continue
		}
		r.pluginInstructions = append(r.pluginInstructions, entry)
		*budget -= len(entry)
	}
}
