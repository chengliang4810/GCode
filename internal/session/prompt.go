package session

import (
	"embed"
	"fmt"
	"html"
	"path/filepath"
	"slices"
	"strings"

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
	Shell        string
	Directory    string
	Instructions []resources.Instruction
	ModelID      string
	ProviderID   string
	Skills       string
	MCP          string
	Warnings     []string
	SideChat     bool
	Child        *contracts.SubagentProfile
	ReadOnlyRole bool
	Memory       memory.Prompt
	Delegates    []contracts.SubagentProfile
	Browser      browser.Engine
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
				scope = "Use only this conversation's isolated temporary tab in headless PinchTab. Use selector references from browser_read_dom and refresh them after page changes."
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
		b.add("shell", "agent/shell.md", agent.EnvironmentInstructions(shell))
	}
	if active["shell"] || active["subagent"] {
		b.markdown("background")
	}
	if active["bash_output"] {
		b.markdown("bash_output")
	}
	if active["kill_shell"] {
		b.markdown("kill_shell")
	}
	if active["task_status"] {
		b.markdown("task_status")
	}
	if active[delegation.SendMessage] {
		b.markdown("coordinator")
	}
	if active[delegation.RespondToCoordinator] {
		b.markdown("report_progress")
	}
}

func (b *systemBuilder) project(files []resources.Instruction) {
	for i, file := range files {
		kind := "project"
		if file.Global {
			kind = "global"
		}
		content := fmt.Sprintf("<project_instructions path=\"%s\">\n%s\n</project_instructions>", html.EscapeString(file.Path), file.Text)
		if i == 0 {
			content = markdownPrompt("project") + "\n\n" + content
		}
		if i == len(files)-1 {
			content += "\n</project_context>"
		}
		b.add(kind, file.Path, content)
	}
}

func (p Prompt) Apply(req *model.Request, goal string) {
	active := make(map[string]bool, len(req.Tools))
	for _, tool := range req.Tools {
		active[tool.Name] = true
	}
	var b systemBuilder
	b.markdown("base")
	b.tools(active, p.Browser, p.Shell)
	b.project(p.Instructions)
	if active["skill"] {
		b.markdown("skills", p.Skills)
	}
	if p.ModelID != "" {
		b.markdown("model", p.ModelID, p.ProviderID)
	}
	b.add("cwd", p.Directory, "<cwd>\n"+filepath.ToSlash(p.Directory)+"\n</cwd>")
	b.dynamic = true
	b.add("memory_rules", "memory/instructions", p.Memory.Rules)
	b.add("memory", "memory/recall", p.Memory.Recall)
	if p.SideChat && p.Child == nil {
		b.markdown("side_chat")
	}
	if p.Child != nil {
		b.add("child", p.Child.SourcePath, fmt.Sprintf(markdownPrompt("child"), p.Child.Prompt))
		if p.ReadOnly() {
			b.markdown("readonly")
		}
	} else if active["subagent"] {
		b.add("delegates", "session/delegation/delegation_prompt.md", delegation.Instructions(p.Delegates))
	}
	if active["tool_search"] {
		b.add("mcp", "tool_search", p.MCP)
	}
	b.warnings(p.Warnings)
	b.add("goal", "session/goal", goal)
	req.System, req.Sections = b.text.String(), b.sections
}

func (b *systemBuilder) warnings(messages []string) {
	if len(messages) == 0 {
		return
	}
	lines := slices.Clone(messages)
	slices.Sort(lines)
	b.markdown("warnings", strings.Join(slices.Compact(lines), "\n"))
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

// AppendWarnings keeps auxiliary requests and manual summaries on the same
// section boundary as conversation requests.
func AppendWarnings(req *model.Request, warnings []string) {
	if len(warnings) == 0 {
		return
	}
	var b systemBuilder
	if len(req.Sections) == 0 {
		b.add("system", "", req.System)
	}
	for i, section := range req.Sections {
		content, ok := sectionContent(*req, i)
		if !ok {
			return
		}
		b.dynamic = section.Dynamic
		if section.Kind == "warnings" {
			_, existing, _ := strings.Cut(content, "\n")
			b.warnings(append(strings.Split(existing, "\n"), warnings...))
			warnings = nil
			continue
		}
		b.add(section.Kind, section.Source, content)
	}
	b.dynamic = true
	b.warnings(warnings)
	req.System, req.Sections = b.text.String(), b.sections
}
