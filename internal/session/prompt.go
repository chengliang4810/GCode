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

	"gcode/internal/browser"
	"gcode/internal/contracts"
	"gcode/internal/memory"
	"gcode/internal/model"
	"gcode/internal/resources"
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
	Shell          string
	Directory      string
	Language       string
	PromptLanguage string
	Instructions   []resources.Instruction
	GitRepository  *bool
	Skills         string
	StartDate      string
	Frozen         model.Prompt
	Child          *contracts.SubagentProfile
	ReadOnlyRole   bool
	Memory         memory.Prompt
	Delegates      []contracts.SubagentProfile
	Browser        browser.Engine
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

func (b *systemBuilder) tools(active map[string]bool, engine browser.Engine) {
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
	if active["tool_search"] {
		b.markdown("mcp")
	}
	if active["html_render"] {
		b.markdown("html_render")
		if active["html_preview"] {
			b.markdown("html_preview")
		}
	}
}

// Stable sections are the persisted snapshot. Missing sections stay absent.
func (p Prompt) frozenText(kind string) (string, string) {
	req := model.Request{System: p.Frozen.System, Sections: p.Frozen.Sections}
	for i, part := range req.Sections {
		if part.Kind == kind && !part.Dynamic {
			text, _ := sectionContent(req, i)
			return text, part.Source
		}
	}
	return "", ""
}

func (p Prompt) PinnedSkills() string {
	if p.Frozen.System == "" {
		return strings.TrimSpace(p.Skills)
	}
	block, _ := p.frozenText("skills")
	_, lines, _ := strings.Cut(block, "\n\n")
	return lines
}

func (p Prompt) SessionDate() string {
	if p.Frozen.System != "" {
		line, _ := p.frozenText("date")
		return strings.TrimSuffix(strings.TrimPrefix(line, "Session start date: "), ".")
	}
	if p.StartDate != "" {
		return p.StartDate
	}
	return time.Now().Format(time.DateOnly)
}

func (p Prompt) InstructionText(kind string, frozen bool) (string, string) {
	if p.Child != nil && p.Child.SkipProjectInstructions {
		return "", ""
	}
	if frozen {
		return p.frozenText(kind)
	}
	for _, file := range p.Instructions {
		if file.Global == (kind == "global") && strings.TrimSpace(file.Text) != "" {
			return strings.Trim(file.Text, "\r\n"), file.Path
		}
	}
	return "", ""
}

func (p Prompt) instructions(b *systemBuilder, kind string) {
	text, source := p.InstructionText(kind, p.Frozen.System != "")
	b.add(kind, source, text)
}

func (p Prompt) Apply(req *model.Request, goal string) {
	active := make(map[string]bool, len(req.Tools))
	for _, tool := range req.Tools {
		active[tool.Name] = true
	}
	var b systemBuilder
	if p.Frozen.System != "" {
		text, source := p.frozenText("base")
		b.add("base", source, text)
	} else {
		b.markdown("base")
	}
	if active["shell"] || active["subagent"] {
		b.markdown("background")
	}
	b.markdown("context_management")
	p.instructions(&b, "global")
	if active["skill"] {
		b.markdown("session_guidance")
	}
	b.tools(active, p.Browser)
	p.instructions(&b, "project")
	if pinned := p.PinnedSkills(); active["skill"] && pinned != "" {
		b.markdown("skills", pinned)
	}
	if p.Frozen.System != "" {
		for _, k := range []string{"environment", "date"} {
			text, source := p.frozenText(k)
			b.add(k, source, text)
		}
	} else {
		gitStatus := "unknown"
		if p.GitRepository != nil {
			gitStatus = strconv.FormatBool(*p.GitRepository)
		}
		b.markdown("environment", filepath.ToSlash(p.Directory), gitStatus, runtime.GOOS, p.Shell, osVersion())
		b.markdown("date", p.SessionDate())

	}
	b.dynamic = true
	language := strings.TrimSpace(p.PromptLanguage)
	if language == "" {
		if strings.EqualFold(strings.TrimSpace(p.Language), "en") || strings.HasPrefix(strings.ToLower(strings.TrimSpace(p.Language)), "en-") {
			language = "English"
		} else {
			language = "中文"
		}
	}
	b.markdown("language", language)
	if p.Memory.Rules != "" {
		b.add("memory_rules", "memory/instructions", "# Memory\n\n"+p.Memory.Rules)
	}
	b.add("memory", "memory/recall", p.Memory.Recall)
	if p.Child != nil {
		b.add("child", p.Child.SourcePath, fmt.Sprintf(markdownPrompt("child"), p.Child.Prompt))
		if p.ReadOnly() {
			b.markdown("readonly")
		}
	}
	if goal != "" {
		b.add("goal", "session/goal", "# Goal\n\n"+goal)
	}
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
