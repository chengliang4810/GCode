package session

import (
	"path/filepath"
	"slices"
	"strings"

	"gcode/internal/agent"
)

func (p Prompt) SelectTools(tools []agent.Tool) []agent.Tool {
	return slices.DeleteFunc(tools, func(tool agent.Tool) bool {
		name := tool.Definition().Name
		if p.ReadOnly() && (name == "write" || name == "edit") {
			return true
		}
		if p.Child == nil {
			return false
		}
		return len(p.Child.Tools) > 0 && !matchesSubagentTool(p.Child.Tools, name) ||
			deniedSubagentTool(p.Child.DisallowedTools, name)
	})
}

func matchesSubagentTool(patterns []string, name string) bool {
	for _, pattern := range patterns {
		if match, _ := filepath.Match(pattern, name); match {
			return true
		}
	}
	return false
}

func deniedSubagentTool(patterns []string, name string) bool {
	for _, pattern := range patterns {
		// Never broaden access by dropping an argument-constrained denial.
		if i := strings.IndexByte(pattern, '('); i >= 0 {
			pattern = pattern[:i]
		}
		if match, _ := filepath.Match(pattern, name); match {
			return true
		}
	}
	return false
}
