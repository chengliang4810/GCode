package session

import (
	"embed"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"gcode/internal/agent"
	"gcode/internal/browser"
	"gcode/internal/contracts"
	"gcode/internal/memory"
	"gcode/internal/model"
	"gcode/internal/resources"
	"gcode/internal/session/delegation"
)

//go:embed prompts/*.md
var promptFiles embed.FS

func markdownPrompt(name string) string {
	data, err := promptFiles.ReadFile("prompts/" + name + ".md")
	if err != nil {
		panic(err)
	}
	return strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n"))
}

type Prompt struct {
	Shell         string
	Directory     string
	Instructions  []resources.Instruction
	GitRepository *bool
	Skills        string
	MCP           string
	Child         *contracts.SubagentProfile
	ReadOnlyRole  bool
	Memory        memory.Prompt
	Delegates     []contracts.SubagentProfile
	Browser       browser.Engine
}

func (p Prompt) ReadOnly() bool {
	return p.ReadOnlyRole || p.Child != nil && contracts.IsReadOnlySubagent(p.Child.ID)
}

type systemBuilder struct {
	text     strings.Builder
	sections []model.SystemSection
	dynamic  bool
}

func (b *systemBuilder) add(kind, source, content string) {
	if content == "" {
		return
	}
	if b.text.Len() > 0 {
		b.text.WriteString("\n\n")
	}
	b.sections = append(b.sections, model.SystemSection{Kind: kind, Source: source, Start: b.text.Len(), Dynamic: b.dynamic})
	b.text.WriteString(content)
}

func (b *systemBuilder) markdown(name string, args ...any) {
	text := markdownPrompt(name)
	if len(args) != 0 {
		text = fmt.Sprintf(text, args...)
	}
	b.add(name, "session/prompts/"+name+".md", text)
}

func (b *systemBuilder) tools(active map[string]bool, engine browser.Engine, shell string) {
	var tools, rules []string
	for _, name := range []string{"read", "grep", "glob", "shell", "edit", "write"} {
		if !active[name] {
			continue
		}
		snippet, rule, _ := strings.Cut(markdownPrompt(name), "\n")
		tools = append(tools, snippet)
		if name == "shell" {
			rules = append([]string{rule}, rules...)
		} else {
			rules = append(rules, rule)
		}
	}
	if len(tools) == 0 {
		tools = []string{"(none)"}
	}
	b.markdown("tools", strings.Join(tools, "\n"))
	if active["html_render"] {
		b.markdown("html_render")
		if active["html_preview"] {
			b.markdown("html_preview")
		}
	}
	for name := range active {
		if contracts.ToolKindFor(name) == contracts.ToolBrowser {
			scope := "Use only this conversation's isolated temporary tab in GCode. Use page scripts only on the user's own local development or test page."
			switch engine {
			case browser.Isolated:
				scope = "Use only this conversation's isolated temporary tab in headless PinchTab. Use selector references from browser_read in dom mode and refresh them after page changes."
			case browser.Chrome:
				scope = "Use only the Chrome tab explicitly shared with this conversation. Read it before navigating. Stay on that origin. Actions affect the user's live tab. Closing releases sharing and leaves the tab open."
			}
			b.markdown("browser", scope)
			break
		}
	}
	rules = append(rules, markdownPrompt("rules"))
	b.add("rules", "session/prompts/rules.md", "<rules>\n"+strings.Join(rules, "\n")+"\n</rules>")
	if active["shell"] {
		b.add("shell", "agent/shell.md", agent.ShellInstructions(shell))
	}
	if active["shell"] || active["subagent"] {
		b.markdown("background")
	}
}

func (p Prompt) Apply(req *model.Request, goal string) {
	active := make(map[string]bool, len(req.Tools))
	for _, tool := range req.Tools {
		active[tool.Name] = true
	}
	var b systemBuilder
	b.markdown("base")
	if active["skill"] {
		b.markdown("session_guidance")
	}
	for _, file := range p.Instructions {
		if file.Global {
			b.add("global", file.Path, strings.Trim(file.Text, "\r\n"))
		}
	}
	b.tools(active, p.Browser, p.Shell)
	for _, file := range p.Instructions {
		if !file.Global {
			b.add("project", file.Path, strings.Trim(file.Text, "\r\n"))
		}
	}
	if active["skill"] && strings.TrimSpace(p.Skills) != "" {
		b.markdown("skills", strings.TrimSpace(p.Skills))
	}
	gitStatus := "unknown"
	if p.GitRepository != nil {
		gitStatus = strconv.FormatBool(*p.GitRepository)
	}
	b.markdown("environment", filepath.ToSlash(p.Directory), gitStatus, runtime.GOOS, p.Shell, osVersion())
	if p.Child == nil && active["subagent"] {
		b.add("delegates", "session/delegation/delegation_prompt.md", delegation.Instructions(p.Delegates))
	}
	if active["tool_search"] {
		b.add("mcp", "tool_search", p.MCP)
	}
	b.markdown("date", time.Now().Format(time.DateOnly))
	b.dynamic = true
	b.add("memory_rules", "memory/instructions", p.Memory.Rules)
	b.add("memory", "memory/recall", p.Memory.Recall)
	if p.Child != nil {
		b.add("child", p.Child.SourcePath, fmt.Sprintf(markdownPrompt("child"), p.Child.Prompt))
		if p.ReadOnly() {
			b.markdown("readonly")
		}
	}
	b.add("goal", "session/goal", goal)
	req.System, req.Sections = b.text.String(), b.sections
}

// StoredPrompt keeps request-local recall out of forks and manual compaction.
func StoredPrompt(req model.Request) model.Prompt {
	p := model.ClonePrompt(model.Prompt{
		CacheRoot: req.CacheRoot, System: req.System, Sections: req.Sections, Tools: req.Tools, Effort: req.Effort,
	})
	if !slices.ContainsFunc(req.Sections, func(s model.SystemSection) bool { return s.Kind == "memory" }) {
		return p
	}
	var b systemBuilder
	for i, section := range req.Sections {
		if section.Kind == "memory" {
			continue
		}
		content, ok := sectionContent(req, i)
		if !ok {
			p.System, p.Sections = "", nil
			return p
		}
		b.dynamic = section.Dynamic
		b.add(section.Kind, section.Source, content)
	}
	p.System, p.Sections = b.text.String(), b.sections
	return p
}

func sectionContent(req model.Request, i int) (string, bool) {
	content, ok := req.SectionText(i)
	if i+1 < len(req.Sections) {
		content = strings.TrimSuffix(content, "\n\n")
	}
	return content, ok
}
