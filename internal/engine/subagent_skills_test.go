package engine

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/model"
)

func TestSubagentPreloadsAvailableSkillPrompts(t *testing.T) {
	const (
		projectPrompt = "PROJECT_REVIEW_SKILL_BODY"
		pluginPrompt  = "PLUGIN_REVIEW_SKILL_BODY"
		manualPrompt  = "MANUAL_ONLY_SKILL_BODY"
		dynamic       = "!`printf STARTUP_COMMAND_OUTPUT`"
	)
	var parentCalls, childCalls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		messages := fmt.Sprint(body["messages"])
		switch {
		case strings.Contains(messages, "FILE_AGENT_PROMPT"):
			childCalls.Add(1)
			if strings.Count(messages, projectPrompt) != 1 || !strings.Contains(messages, dynamic) ||
				strings.Contains(messages, pluginPrompt) || strings.Contains(messages, manualPrompt) {
				t.Errorf("project agent received unexpected preloaded skill content: %s", messages)
			}
		case strings.Contains(messages, "PLUGIN_AGENT_PROMPT"):
			childCalls.Add(1)
			if strings.Count(messages, pluginPrompt) != 1 || !strings.Contains(messages, "Base directory:") ||
				strings.Contains(messages, "${CLAUDE_SKILL_DIR}") || strings.Contains(messages, projectPrompt) {
				t.Errorf("plugin agent did not receive its own skill with the resolved directory: %s", messages)
			}
		default:
			if strings.Contains(messages, projectPrompt) || strings.Contains(messages, pluginPrompt) || strings.Contains(messages, manualPrompt) {
				t.Error("preloaded skill content leaked into the parent")
			}
			switch parentCalls.Add(1) {
			case 1:
				subagentCall(w, `{"description":"Project review","prompt":"Review findings","subagent_type":"file-reviewer"}`)
				return
			case 2:
				subagentCall(w, `{"description":"Plugin review","prompt":"Review findings","subagent_type":"sample:plugin-reviewer"}`)
				return
			}
		}
		subagentText(w, model.Chat, "Review done.")
	}))
	defer provider.Close()
	core, workspace := subagentCore(t, provider.URL, provider.URL, model.Chat)
	writePluginFile(t, workspace, ".agents/agents/file-reviewer.md",
		"---\nname: file-reviewer\ndescription: Review evidence\ntools: [Read]\n"+
			"skills: [go-review, missing, manual-only, go-review]\n---\nFILE_AGENT_PROMPT")
	writePluginFile(t, workspace, ".agents/skills/go-review/SKILL.md",
		"---\nname: go-review\ndescription: Review Go\ncontext: fork\n---\n"+projectPrompt+"\n"+dynamic)
	writePluginFile(t, workspace, ".agents/skills/manual-only/SKILL.md",
		"---\nname: manual-only\ndescription: Manual review\ndisable-model-invocation: true\n---\n"+manualPrompt)
	market := t.TempDir()
	writePluginFile(t, market, ".claude-plugin/marketplace.json",
		`{"name":"fixture","owner":{"name":"fixture"},"plugins":[{"name":"sample","source":"./sample"}]}`)
	writePluginFile(t, market, "sample/.claude-plugin/plugin.json", `{"name":"sample","version":"1.0.0"}`)
	writePluginFile(t, market, "sample/agents/plugin-reviewer.md",
		"---\nname: plugin-reviewer\ndescription: Review with plugin guidance\n"+
			"skills: [plugin-review, 'sample:plugin-review']\n---\nPLUGIN_AGENT_PROMPT")
	writePluginFile(t, market, "sample/skills/plugin-review/SKILL.md",
		"---\nname: plugin-review\ndescription: Plugin review\n---\n"+pluginPrompt+"\nRead the checklist in ${CLAUDE_SKILL_DIR}.")
	installRuntimeFixture(t, core, market)
	startSubagentParent(t, core)
	waitSubagentState(t, core, runsFinished)
	if parentCalls.Load() != 3 || childCalls.Load() != 2 {
		t.Fatalf("unexpected execution: parent=%d child=%d", parentCalls.Load(), childCalls.Load())
	}
}
