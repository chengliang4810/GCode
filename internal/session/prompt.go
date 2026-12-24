package session

import (
	"embed"
	"fmt"
	"html"
	"path/filepath"
	"slices"
	"strings"

	"gcode/internal/agent"
	"gcode/internal/contracts"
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
	Directory    string
	Instructions []resources.Instruction
	ModelID      string
	ProviderID   string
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

func (b *systemBuilder) tools(active map[string]bool) {
	var tools, rules []string
	for _, name := range []string{"read", "shell", "edit", "write"} {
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
	rules = append(rules, markdownPrompt("rules"))
	b.add("rules", "session/prompts/rules.md", "<rules>\n"+strings.Join(rules, "\n")+"\n</rules>")
	if active["shell"] {
		b.add("shell", "agent/shell.md", agent.EnvironmentInstructions(contracts.DefaultShell()))
	}
	if active["shell"] || active["subagent"] {
		b.markdown("background")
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
	b.tools(active)
	b.project(p.Instructions)
	if p.Skills != "" && (active["read"] || active["shell"]) {
		reader := "the read tool"
		if !active["read"] {
			reader = "shell"
		}
		b.markdown("skills", reader, p.Skills)
	}
	if p.ModelID != "" {
		b.markdown("model", p.ModelID, p.ProviderID)
	}
	b.add("cwd", p.Directory, "<cwd>\n"+filepath.ToSlash(p.Directory)+"\n</cwd>")
	b.dynamic = true
	if p.PlanMode {
		b.markdown("plan")
	}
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
		content, ok := req.SectionText(i)
		if !ok {
			return
		}
		if i+1 < len(req.Sections) {
			content = strings.TrimSuffix(content, "\n\n")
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
