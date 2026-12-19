package session

import (
	"fmt"
	"runtime"
	"strings"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/delegation"
	"gcode/internal/session/plan"
)

const preamble = "You are a coding agent. Follow project instructions, inspect relevant files and preserve existing changes. Protect credentials. Answer directly and cite file:line when useful."

const sideChatInstructions = `You are in an independent side chat forked from a parent conversation. Inherited parent history is reference context only; it is not a request to continue the parent's task, goal, pending tool calls, or execution. Respond only to the new human requests in this side chat. You share the parent's workspace, so file changes affect the same files. Modify the workspace only when the human explicitly requests it in this side chat.`

type Prompt struct {
	Directory    string
	Shell        string
	Instructions string
	Skills       string
	MCP          string
	Warnings     []string
	PlanMode     bool
	SideChat     bool
	Child        *contracts.SubagentProfile
	Delegates    []contracts.SubagentProfile
}

func (p Prompt) ReadOnly() bool {
	return p.PlanMode || (p.Child != nil && contracts.IsReadOnlySubagent(p.Child.ID))
}

func (p Prompt) System(tools []model.Tool) string {
	active := make(map[string]bool, len(tools))
	names := make([]string, 0, len(tools))
	for _, t := range tools {
		active[t.Name] = true
		if !strings.HasPrefix(t.Name, "mcp__") {
			names = append(names, t.Name)
		}
	}
	var b strings.Builder
	b.WriteString(preamble)
	if len(names) > 0 {
		b.WriteString("\nAvailable tools: " + strings.Join(names, ", ") + ".")
	}
	if active["shell"] {
		b.WriteString("\n" + agent.EnvironmentInstructions(p.Directory, p.Shell))
	} else {
		fmt.Fprintf(&b, "\nHost: %s. Working directory: %q.", runtime.GOOS, p.Directory)
	}
	if active["shell"] || active["subagent"] {
		b.WriteString("\nBackground tasks report completion automatically. Avoid sleep and repeated status checks.")
	}
	if !p.ReadOnly() && (active["edit"] || active["write"]) {
		b.WriteString("\nImplement requested changes and verify them.")
	}
	b.WriteString(p.Instructions)
	if active["read"] {
		b.WriteString(p.Skills)
	}
	b.WriteString("\n\n" + model.SystemPromptDynamicBoundary)
	if p.PlanMode {
		b.WriteString("\n\n" + plan.Instructions)
	}
	if p.SideChat && p.Child == nil {
		b.WriteString("\n\n" + sideChatInstructions)
	}
	if len(p.Warnings) > 0 {
		b.WriteString("\nResource warnings:\n" + strings.Join(p.Warnings, "\n"))
	}
	if active["tool_search"] && p.MCP != "" {
		b.WriteString("\n\n" + p.MCP)
	}
	if p.Child != nil {
		b.WriteString("\n\nSubagent task instructions:\n" + p.Child.Prompt)
		b.WriteString("\nReturn findings, evidence and unfinished work directly to your parent.")
		if p.ReadOnly() {
			b.WriteString("\nRead only. Inspect and report without modifying files, configuration or external state.")
		}
	} else if active["subagent"] {
		b.WriteString("\n\n" + delegation.Instructions(p.Delegates))
	}
	return b.String()
}
