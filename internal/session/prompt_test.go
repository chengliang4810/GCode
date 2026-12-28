package session

import (
	"slices"
	"strings"
	"testing"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/memory"
	"gcode/internal/model"
	"gcode/internal/resources"
)

func TestPromptUsesAvailableToolsOnly(t *testing.T) {
	p := Prompt{Shell: "bash", Directory: t.TempDir(), Skills: "\nSKILL.md", MCP: "discovery list", Instructions: []resources.Instruction{{Path: "AGENTS.md", Text: "Project instructions"}}}
	read := []model.Tool{{Name: "read"}}
	req := model.Request{Tools: read}
	p.Apply(&req, "")
	text := req.System
	if strings.Contains(text, "- shell:") || strings.Contains(text, "Shell:") || strings.Contains(text, "rg --files") || strings.Contains(text, "discovery list") || strings.Contains(text, "SKILL.md") || !strings.Contains(text, "Project instructions") {
		t.Fatal(text)
	}
	p.Child = &contracts.SubagentProfile{ID: "Explore", Prompt: "Review the checkout"}
	tools := []model.Tool{{Name: "shell"}, {Name: "skill"}, {Name: "tool_search"}}
	req.Tools = tools
	p.Apply(&req, "")
	text = req.System
	if !strings.Contains(text, "Shell: "+p.Shell) || !strings.Contains(text, "Read only.") || !strings.Contains(text, "rg --files") || !strings.Contains(text, "Use skill with") || !strings.Contains(text, "discovery list") || strings.Contains(text, "Implement requested changes") {
		t.Fatal(text)
	}
}

func TestStablePromptAcrossGoalAndResourceChanges(t *testing.T) {
	p := Prompt{
		Directory: t.TempDir(), ModelID: "m", ProviderID: "p",
		Warnings:     []string{"zeta warning", "alpha warning", "alpha warning"},
		Instructions: []resources.Instruction{{Path: "AGENTS.md", Text: "Keep SYSTEM_PROMPT_DYNAMIC_BOUNDARY intact."}},
	}
	req := model.Request{Tools: []model.Tool{{Name: "read"}, {Name: "shell"}, {Name: "edit"}, {Name: "write"}}}
	p.Apply(&req, "first goal")
	first := req.System
	if strings.Count(first, "alpha warning") != 1 || !strings.Contains(first, "alpha warning\nzeta warning") {
		t.Fatal("warnings were not sorted and deduplicated")
	}
	slices.Reverse(req.Tools)
	slices.Reverse(p.Warnings)
	p.Apply(&req, "next goal")
	if req.System != strings.TrimSuffix(first, "first goal")+"next goal" || strings.Count(req.System, "<cwd>") != 1 || !strings.Contains(req.System, "Keep SYSTEM_PROMPT_DYNAMIC_BOUNDARY intact.") {
		t.Fatal("resource ordering or a goal update changed the prefix")
	}
	for _, section := range req.Sections {
		if section.Dynamic != (section.Kind == "warnings" || section.Kind == "goal") {
			t.Fatalf("unexpected boundary: %+v", section)
		}
	}
	p.Apply(&req, "")
	if !strings.HasPrefix(req.System, strings.Split(first, "Resource warnings:")[0]) || strings.Contains(req.System, "next goal") {
		t.Fatal("changing mode lost the stable prefix or retained stale context")
	}
}

func TestStoredPromptOmitsRecalledMemory(t *testing.T) {
	for _, goal := range []string{"", "test goal"} {
		p := Prompt{Directory: t.TempDir(), Memory: memory.Prompt{Rules: "Use memory for durable facts", Recall: "Related memories: 独立的项目偏好"}}
		req := model.Request{CacheRoot: "root", Effort: "high", Tools: []model.Tool{{Name: "memory"}}}
		p.Apply(&req, goal)
		stored := StoredPrompt(req)
		if !strings.Contains(req.System, p.Memory.Recall) || !strings.Contains(stored.System, p.Memory.Rules) || stored.CacheRoot != req.CacheRoot || stored.Effort != req.Effort || len(stored.Tools) != 1 {
			t.Fatal("storing the prefix changed the live request or lost the model selection")
		}
		p.Memory.Recall = ""
		p.Apply(&req, goal)
		if stored.System != req.System || !slices.Equal(stored.Sections, req.Sections) {
			t.Fatalf("stored prompt differs from a fresh prompt without recall: %+v", stored.Sections)
		}
	}
}

func TestSummaryWarningsMergeWithoutChangingOtherSections(t *testing.T) {
	p := Prompt{Directory: t.TempDir(), Warnings: []string{"shared", "old"}}
	req := model.Request{}
	p.Apply(&req, "goal text")
	previous := req.System
	AppendWarnings(&req, []string{"shared"})
	if previous != req.System {
		t.Fatal("repeating a warning changed the request")
	}
	AppendWarnings(&req, []string{"new", "shared", "new"})
	if req.System != strings.Replace(previous, "old\nshared", "new\nold\nshared", 1) {
		t.Fatal("warning merge changed other sections")
	}
	last := len(req.Sections) - 1
	if goal, ok := req.SectionText(last); !ok || goal != "goal text" || req.Sections[last-1].Kind != "warnings" {
		t.Fatal("misaligned source references after merging warnings")
	}
}

func TestSearchToolsRespectReadOnlyAndAllowlist(t *testing.T) {
	tools, tasks := agent.NewToolSet(t.Context(), agent.RunToolOptions{})
	defer tasks.Close()
	for _, only := range []string{"", "grep", "glob"} {
		p := Prompt{Child: &contracts.SubagentProfile{ID: "Explore"}}
		if only != "" {
			p.Child.Tools = []string{only}
		}
		req := model.Request{}
		for _, tool := range p.SelectTools(slices.Clone(tools)) {
			req.Tools = append(req.Tools, tool.Definition())
		}
		p.Apply(&req, "")
		for _, name := range []string{"grep", "glob", "write", "edit"} {
			want := (name == "grep" || name == "glob") && (only == "" || only == name)
			if strings.Contains(req.System, "- "+name+":") != want || strings.Contains(req.System, "Prefer "+name+" ") != want {
				t.Fatalf("filter %q tool %s: %s", only, name, req.System)
			}
		}
	}
}
