package session

import (
	"strings"
	"testing"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestPromptUsesAvailableToolsOnly(t *testing.T) {
	p := Prompt{Directory: t.TempDir(), Shell: agent.DefaultShell(), Skills: "\nSKILL.md", MCP: "discovery list", Instructions: "\nProject instructions"}
	read := []model.Tool{{Name: "read"}}
	text := p.System(read)
	if strings.Contains(text, "shell") || strings.Contains(text, "rg --files") || strings.Contains(text, "discovery list") || !strings.Contains(text, "SKILL.md") || !strings.Contains(text, "Project instructions") {
		t.Fatal(text)
	}
	p.Child = &contracts.SubagentProfile{ID: "Explore", Prompt: "Review the checkout"}
	tools := []model.Tool{{Name: "shell"}, {Name: "tool_search"}}
	text = p.System(tools)
	if !strings.Contains(text, "Read only.") || !strings.Contains(text, "rg --files") || strings.Contains(text, "SKILL.md") || !strings.Contains(text, "discovery list") || strings.Contains(text, "Implement requested changes") {
		t.Fatal(text)
	}
}
