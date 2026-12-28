package session

import (
	"path/filepath"
	"slices"
	"strings"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/mcp"
)

func (p Prompt) SelectTools(tools []agent.Tool) []agent.Tool {
	tools = slices.DeleteFunc(tools, func(tool agent.Tool) bool {
		def := tool.Definition()
		name := def.Name
		if p.ReadOnly() {
			if name == "write" || name == "edit" {
				return true
			}
			if contracts.ToolKindFor(name) == contracts.ToolBrowser {
				switch name {
				case "browser_open", "browser_read", "browser_read_dom", "browser_screenshot", "browser_scroll", "browser_console", "browser_close":
				default:
					return true
				}
			}
		}
		if p.Child == nil {
			return false
		}
		// A shared rule name may deny every collision but must never grant
		// access to additional tools through an exact allowlist entry.
		if len(p.Child.Tools) > 0 && !matchesSubagentTool(p.Child.Tools, name) {
			return true
		}
		return deniedSubagentTool(p.Child.DisallowedTools, def.RuleName(), name)
	})
	for i, tool := range tools {
		if search, ok := tool.(mcp.SearchTool); ok {
			allowed := make(map[string]bool, len(tools))
			for _, selected := range tools {
				allowed[selected.Definition().Name] = true
			}
			tools[i] = search.Restrict(allowed)
		}
	}
	return tools
}

func matchesSubagentTool(patterns []string, name string) bool {
	for _, pattern := range patterns {
		if match, _ := filepath.Match(pattern, name); match {
			return true
		}
	}
	return false
}

func deniedSubagentTool(patterns []string, ruleName, callName string) bool {
	for _, pattern := range patterns {
		// Never broaden access by dropping an argument-constrained denial.
		if i := strings.IndexByte(pattern, '('); i >= 0 {
			pattern = pattern[:i]
		}
		if match, _ := filepath.Match(pattern, ruleName); match {
			return true
		}
		if callName != ruleName {
			if match, _ := filepath.Match(pattern, callName); match {
				return true
			}
		}
	}
	return false
}
