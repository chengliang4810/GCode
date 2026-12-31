package session

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/memory"
	"gcode/internal/model"
	"gcode/internal/resources"
)

func TestPromptToolGuidance(t *testing.T) {
	req := model.Request{Tools: []model.Tool{{Name: "shell"}, {Name: "task_status"}}}
	Prompt{}.Apply(&req, "")
	for _, token := range []string{"bash_output", "kill_shell", "task_status", "/<skill-name>", "# Skills"} {
		if strings.Contains(req.System, token) {
			t.Errorf("unexpected guidance for %s", token)
		}
	}
	if !strings.Contains(req.System, markdownPrompt("background")) {
		t.Error("missing automatic notification guidance")
	}
	req.Tools = append(req.Tools, model.Tool{Name: "skill"})
	Prompt{}.Apply(&req, "")
	if strings.Count(req.System, "/<skill-name>") != 1 || strings.Contains(req.System, "# Pinned Skills") {
		t.Error("expected skill guidance without an empty catalog")
	}
}

func TestPromptLanguageUsesConfiguredOverrideOrInterfaceLanguage(t *testing.T) {
	for _, tc := range []struct {
		name, interfaceLanguage, override, want string
	}{
		{"default Chinese", "zh-CN", "", "Always respond in 中文."},
		{"default English", "en", "", "Always respond in English."},
		{"custom language", "zh-CN", "日本語", "Always respond in 日本語."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := model.Request{Tools: []model.Tool{{Name: "read"}}}
			Prompt{Language: tc.interfaceLanguage, PromptLanguage: tc.override}.Apply(&req, "")
			if !strings.Contains(req.System, tc.want) {
				t.Fatalf("missing language instruction %q in %s", tc.want, req.System)
			}
		})
	}
}

func TestPromptEnvironmentEndsStaticPrefix(t *testing.T) {
	p := Prompt{Shell: agent.DetectShell().Name, Directory: t.TempDir(), GitRepository: new(true), Memory: memory.Prompt{Rules: "Memory rules"}}
	req := model.Request{Tools: []model.Tool{{Name: "shell"}}}
	before := time.Now().Format(time.DateOnly)
	p.Apply(&req, "goal")
	after := time.Now().Format(time.DateOnly)
	if !strings.HasPrefix(req.System, "You are an expert agent,") || strings.Contains(req.System, "<model>") || strings.Contains(req.System, "<cwd>") {
		t.Fatal("unexpected identity or obsolete prompt section")
	}
	for _, rule := range []string{"web_fetch", "web_search", "# Harness", "file_path:line_number", "<system-reminder>", "Never commit secrets"} {
		if !strings.Contains(req.System, rule) {
			t.Errorf("missing %q", rule)
		}
	}
	environmentIndex := slices.IndexFunc(req.Sections, func(section model.SystemSection) bool { return section.Kind == "environment" })
	dateIndex := slices.IndexFunc(req.Sections, func(section model.SystemSection) bool { return section.Kind == "date" })
	languageIndex := slices.IndexFunc(req.Sections, func(section model.SystemSection) bool { return section.Kind == "language" })
	if environmentIndex < 0 || dateIndex < 0 || languageIndex < 0 || dateIndex <= environmentIndex || req.Sections[dateIndex].Dynamic || !req.Sections[languageIndex].Dynamic {
		t.Fatalf("unexpected boundary: %+v", req.Sections)
	}
	env := "# Environment\n\nYou have been invoked in the following environment:\n- Primary working directory: " + filepath.ToSlash(p.Directory) + "\n- Is a Git repository: true\n- Platform: " + runtime.GOOS + "\n- Shell: " + p.Shell + "\n- OS version: " + osVersion()
	prefix := req.System[:req.Sections[languageIndex].Start]
	if !strings.HasSuffix(prefix, env+"\n\nSession start date: "+before+".\n\n") && !strings.HasSuffix(prefix, env+"\n\nSession start date: "+after+".\n\n") {
		t.Fatalf("unexpected environment or date: %s", prefix[req.Sections[environmentIndex].Start:])
	}
	t.Log(prefix[req.Sections[environmentIndex].Start:])
}

func TestPromptUsesAvailableToolsOnly(t *testing.T) {
	p := Prompt{Shell: "bash", Directory: t.TempDir(), Skills: "\nSKILL.md", Instructions: []resources.Instruction{{Path: "AGENTS.md", Text: "Project instructions"}}}
	read := []model.Tool{{Name: "read"}}
	req := model.Request{Tools: read}
	p.Apply(&req, "")
	text := req.System
	if strings.Contains(text, "- shell:") || !strings.Contains(text, "- Shell: bash") || strings.Contains(text, "rg --files") || strings.Contains(text, "discovery list") || strings.Contains(text, "SKILL.md") || !strings.Contains(text, "Project instructions") {
		t.Fatal(text)
	}
	p.Child = &contracts.SubagentProfile{ID: "Explore", Prompt: "Review the checkout"}
	tools := []model.Tool{{Name: "shell"}, {Name: "skill"}, {Name: "tool_search"}}
	req.Tools = tools
	p.Apply(&req, "")
	text = req.System
	if !strings.Contains(text, "Shell: "+p.Shell) || !strings.Contains(text, "Read only.") || strings.Contains(text, "rg --files") || !strings.Contains(text, "# Skills") || !strings.Contains(text, "# MCP Servers") || strings.Contains(text, "Implement requested changes") {
		t.Fatal(text)
	}
}

func TestStablePromptAcrossGoalAndResourceChanges(t *testing.T) {
	p := Prompt{
		Directory:    t.TempDir(),
		Instructions: []resources.Instruction{{Path: "AGENTS.md", Text: "Keep SYSTEM_PROMPT_DYNAMIC_BOUNDARY intact."}},
	}
	req := model.Request{Tools: []model.Tool{{Name: "read"}, {Name: "shell"}, {Name: "edit"}, {Name: "write"}}}
	p.Apply(&req, "first goal")
	first := req.System
	slices.Reverse(req.Tools)
	p.Apply(&req, "next goal")
	if req.System != strings.TrimSuffix(first, "first goal")+"next goal" || strings.Count(req.System, "# Environment") != 1 || !strings.Contains(req.System, "Keep SYSTEM_PROMPT_DYNAMIC_BOUNDARY intact.") {
		t.Fatal("resource ordering or a goal update changed the prefix")
	}
	for _, section := range req.Sections {
		if section.Dynamic != (section.Kind == "goal" || section.Kind == "language") {
			t.Fatalf("unexpected boundary: %+v", section)
		}
	}
	p.Apply(&req, "")
	if req.System != strings.TrimSuffix(first, "\n\n# Goal\n\nfirst goal") {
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
			if slices.ContainsFunc(req.Tools, func(tool model.Tool) bool { return tool.Name == name }) != want {
				t.Fatalf("filter %q tool %s: %s", only, name, req.System)
			}
		}
	}
}

func TestPromptInsertsRawInstructionsAroundTools(t *testing.T) {
	p := Prompt{Skills: "pinned", Instructions: []resources.Instruction{
		{Path: "project/AGENTS.override.md", Text: "\n\n# Local\n\n    code\n"},
		{Path: "global/AGENTS.md", Global: true, Text: "\r\n# Global & <text>\r\n\r\n"},
	}}
	req := model.Request{Tools: []model.Tool{{Name: "skill"}}}
	p.Apply(&req, "")
	if !strings.HasPrefix(req.System, markdownPrompt("base")+"\n\n"+markdownPrompt("context_management")+"\n\n# Global & <text>\n\n"+markdownPrompt("session_guidance")+"\n\n# Local") ||
		!strings.Contains(req.System, "# Local\n\n    code\n\n# Pinned Skills") {
		t.Fatal("instruction order, spacing or body changed")
	}
	for _, file := range p.Instructions {
		if strings.Contains(req.System, file.Path) {
			t.Fatal("instruction path in prompt")
		}
	}
	for i, section := range req.Sections {
		if section.Kind != "global" && section.Kind != "project" {
			continue
		}
		text, ok := req.SectionText(i)
		if !ok || section.Dynamic || !strings.HasPrefix(text, "# ") {
			t.Fatalf("bad instruction section: %+v", section)
		}
	}
	p.Instructions = []resources.Instruction{{Text: "\r\n", Global: true}, {Text: ""}}
	p.Apply(&req, "")
	empty := req.System
	p.Instructions = nil
	p.Apply(&req, "")
	if empty != req.System {
		t.Fatal("empty files added prompt content")
	}
}

func TestSubagentSharesPromptPrefixUntilRole(t *testing.T) {
	p := Prompt{Directory: t.TempDir()}
	req := model.Request{Tools: []model.Tool{{Name: "send_message"}, {Name: "read"}}}
	p.Apply(&req, "")
	prefix := req.System
	p.Child = &contracts.SubagentProfile{ID: "Explore", Prompt: "Check the code"}
	p.Apply(&req, "")
	if strings.Contains(prefix, "send_message") || !strings.HasPrefix(req.System, prefix+"\n\nSubagent task instructions:") {
		t.Fatal("role guidance changed the shared prefix")
	}
}
