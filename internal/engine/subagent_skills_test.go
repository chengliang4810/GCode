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

func TestSubagentDiscoversSkillsWithoutPreloadingTheirBodies(t *testing.T) {
	const (
		projectPrompt = "PROJECT_REVIEW_SKILL_BODY"
	)
	var parentCalls, childCalls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		messages := fmt.Sprint(body["messages"])
		if strings.Contains(messages, projectPrompt) || !strings.Contains(messages, "go-review") || !strings.Contains(messages, "SKILL.md") {
			t.Errorf("expected skill metadata only: %s", messages)
		}
		if strings.Contains(messages, "FILE_AGENT_PROMPT") {
			childCalls.Add(1)
		} else if parentCalls.Add(1) == 1 {
			subagentCall(w, `{"description":"Project review","prompt":"Review findings","subagent_type":"file-reviewer"}`)
			return
		}
		subagentText(w, model.Chat, "Review done.")
	}))
	defer provider.Close()
	core, workspace := subagentCore(t, provider.URL, provider.URL, model.Chat)
	writeAgentFile(t, workspace, ".gcode/agents/file-reviewer.md",
		"---\nname: file-reviewer\ndescription: Review evidence\n---\nFILE_AGENT_PROMPT")
	writeAgentFile(t, workspace, ".agents/skills/go-review/SKILL.md",
		"---\nname: go-review\ndescription: Review Go\n---\n"+projectPrompt)
	startSubagentParent(t, core)
	waitSubagentState(t, core, runsFinished)
	if parentCalls.Load() != 2 || childCalls.Load() != 1 {
		t.Fatalf("unexpected execution: parent=%d child=%d", parentCalls.Load(), childCalls.Load())
	}
}
