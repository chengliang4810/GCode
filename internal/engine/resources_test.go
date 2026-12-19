package engine

import (
	"context"
	"encoding/json"
	"gcode/internal/resources"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestPromptReferencesResolveHostResources(t *testing.T) {
	core, root := resourceCore(t)
	writeResourceFile(t, root, "skills/docs/SKILL.md", "---\nname: docs\ndescription: Documentation\n---\nPRIVATE SKILL INSTRUCTIONS")
	writeResourceFile(t, root, "prompts/review.md", "Review $ARGUMENTS")
	saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &contracts.MCPServerInput{ID: "tools", Name: "tools", Transport: "stdio", Command: "unstarted-test-command", Enabled: true}})
	ref := contracts.PromptReference{Kind: "skill", ID: "docs", Label: "文档"}
	mcp := contracts.PromptReference{Kind: "mcp", ID: "tools", Label: "工具"}
	leading, err := resources.ExpandPrompt(root, "", ref.Markdown()+" task")
	if err != nil || !strings.Contains(leading, "PRIVATE SKILL INSTRUCTIONS") || !strings.HasSuffix(leading, "\n\ntask") {
		t.Fatalf("leading skill command expansion: %q %v", leading, err)
	}
	prompt, err := resources.ExpandPrompt(root, "", "/review task "+ref.Markdown()+" "+ref.Markdown()+" "+mcp.Markdown())
	if err != nil || !strings.HasPrefix(prompt, "Review task ") || strings.Contains(prompt, "PRIVATE SKILL INSTRUCTIONS") || strings.Count(prompt, filepath.Join(root, "skills", "docs", "SKILL.md")) != 1 || !strings.Contains(prompt, "MCP server when relevant: tools") || strings.Contains(prompt, "gcode://") {
		t.Fatalf("resource expansion: %q %v", prompt, err)
	}
	ref.ID = "missing"
	if _, err := resources.ExpandPrompt(root, "", ref.Markdown()); err == nil {
		t.Fatal("missing skill remained invocable")
	}
	err = core.SendMessage(context.Background(), contracts.SendMessage{Send: &contracts.SendRequest{Text: "/goal build " + ref.Markdown()}})
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("goal path bypassed resource validation: %v", err)
	}
	if _, err := resources.ExpandPrompt(root, "", (contracts.PromptReference{Kind: "mcp", ID: "missing", Label: "fake"}).Markdown()); err == nil {
		t.Fatal("client label bypassed host validation")
	}
}

func TestPromptWithLeadingAbsolutePathIsNotACommand(t *testing.T) {
	root, cwd := t.TempDir(), t.TempDir()
	for _, text := range []string{
		"/Users/me/notes.md 帮我看看这个文件",
		"/tmp/x.txt",
		"/usr/local/bin 里有什么",
		"/tmp 下有什么",
		"/",
		"/skill:../ghost",
		"/bundle:deploy now",
		"/review",
		"/skill:review",
	} {
		prompt, err := resources.ExpandPrompt(root, cwd, text)
		if err != nil || prompt != text {
			t.Fatalf("path-like prompt %q = %q, %v", text, prompt, err)
		}

	}
}

func TestPromptRegisteredCommandStillExpands(t *testing.T) {
	root := t.TempDir()
	writeResourceFile(t, root, "prompts/review.md", "Review $ARGUMENTS")
	if prompt, err := resources.ExpandPrompt(root, "", "/review these changes"); err != nil || prompt != "Review these changes" {
		t.Fatalf("registered command = %q, %v", prompt, err)
	}
}

func TestPromptMentionAddsFileAndSessionMetadata(t *testing.T) {
	core, _ := resourceCore(t)
	if err := core.CreateSession(context.Background(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	defer core.mu.Unlock()
	session := core.state.Sessions[0]
	wasLoaded := core.journal.Transcripts.Loaded(session.ID)
	core.state.Messages[session.ID] = []contracts.Message{
		{Role: "user", Blocks: []contracts.Block{{Kind: "text", Text: "Previous question"}}},
		{Role: "assistant", Blocks: []contracts.Block{{Kind: "text", Text: "Previous decision"}, {Kind: "tool", Text: "hidden tool output"}}},
		{Role: "assistant", Streaming: true, Blocks: []contracts.Block{{Kind: "text", Text: "unfinished draft"}}},
	}
	file := contracts.PromptReference{Kind: "file", ID: "docs/design notes.md", Label: "Design notes"}
	conversation := contracts.PromptReference{Kind: "session", ID: session.ID, Label: session.Title}
	raw := "Continue with " + file.Markdown() + " " + conversation.Markdown() + " " + conversation.Markdown()
	prompt, err := core.expandPromptLocked("", raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Referenced workspace file: docs/design notes.md", "Referenced session: id=", "read_session"} {
		if strings.Count(prompt, want) != 1 {
			t.Fatalf("expected one occurrence of %q in %q", want, prompt)
		}
	}
	if !strings.Contains(prompt, "name="+strconv.Quote(session.Title)) ||
		!strings.Contains(prompt, "host working directory="+strconv.Quote(session.CWD)) ||
		core.journal.Transcripts.Loaded(session.ID) != wasLoaded {
		t.Fatalf("reference metadata is incomplete or opened the transcript: %q", prompt)
	}
	for _, unexpected := range []string{"Previous question", "Previous decision", "hidden tool output", "unfinished draft", "gcode://"} {
		if strings.Contains(prompt, unexpected) {
			t.Fatalf("unexpected %q in %q", unexpected, prompt)
		}
	}
}

func TestPromptBuiltinAndInlineCommandSemantics(t *testing.T) {
	ref := contracts.PromptReference{Kind: "command", ID: "init", Label: "Init"}
	root := t.TempDir()
	prompt, err := resources.ExpandPrompt(root, "", ref.Markdown()+" task")
	if err != nil || !strings.Contains(prompt, "AGENTS.md") || !strings.HasSuffix(prompt, "task") {
		t.Fatalf("init did not execute: %q %v", prompt, err)
	}
	inline, err := resources.ExpandPrompt(root, "", "你好 "+ref.Markdown())
	if err != nil || inline != "你好 /init" {
		t.Fatalf("inline token executed a command: %q %v", inline, err)
	}
	writeResourceFile(t, root, "prompts/init.md", "SHADOW")
	expanded, err := resources.ExpandPrompt(root, "", "/init")
	if err != nil || strings.Contains(expanded, "SHADOW") {
		t.Fatal("template shadowed built-in")
	}
}

func TestQueueKeepsReferenceDisplaySeparateFromExecution(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goalResponse(w, model.Chat, "Done.", nil, true)
	}))
	raw := (contracts.PromptReference{Kind: "skill", ID: "docs", Label: "文档"}).Markdown()
	core.mu.Lock()
	defer core.mu.Unlock()
	session := newTestSession(t, core, "", "Reference task")
	queued := contracts.QueuedMessage{ID: "queued", SessionID: session.ID, Text: raw, Prompt: "RESOLVED SKILL CONTENT", ModelID: "goal/model", CreatedAt: time.Now()}
	core.state.Queue = append(core.state.Queue, queued)
	if err := core.handoffQueuedLocked(len(core.state.Queue) - 1); err != nil {
		t.Fatal(err)
	}
	messages := core.journal.Transcripts[session.ID].History
	if len(messages) != 1 || messages[0].Text != "RESOLVED SKILL CONTENT" {
		t.Fatalf("execution used canonical display: %+v", messages)
	}
	if got := core.state.Messages[session.ID][0].Blocks[0].Text; got != raw {
		t.Fatalf("transcript lost original input: %q", got)
	}
}

func TestGoalRejectsInvalidStructuredResourceReference(t *testing.T) {
	core, _ := resourceCore(t)
	ctx := context.Background()
	if err := core.CreateSession(ctx, contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := core.Snapshot(ctx)
	err := core.UpdateGoal(ctx, contracts.UpdateGoal{
		Action: contracts.GoalSet, SessionID: snapshot.Sessions[0].ID,
		Goal: &contracts.GoalInput{Objective: "Build the project", References: []contracts.PromptReference{{Kind: "skill", ID: "../ghost", Label: "invalid"}}},
	})
	if err == nil || !strings.Contains(err.Error(), "invalid goal resource") {
		t.Fatalf("structured reference bypassed validation: %v", err)
	}
}

func TestGoalPreservesInlineReferencesAndExecutionInstructions(t *testing.T) {
	var calls atomic.Int32
	core, workspace := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		payload, _ := json.Marshal(body)
		if !strings.Contains(string(payload), "比较A和B的结果") || !strings.Contains(string(payload), "SKILL.md") || strings.Contains(string(payload), "DOC_A") || strings.Contains(string(payload), "DOC_B") {
			t.Error("goal executor must receive selected skill locations without their bodies")
		}
		if calls.Add(1) == 1 {
			goalResponse(w, model.Chat, "", &model.Call{ID: "finish", Name: "update_goal", Arguments: `{"status":"complete"}`}, true)
			return
		}
		goalResponse(w, model.Chat, "Comparison completed.", nil, true)
	}))
	writeResourceFile(t, workspace, ".gcode/skills/A/SKILL.md", "---\nname: A\ndescription: Local skill\n---\nDOC_A")
	writeResourceFile(t, core.storage.ConfigDirectory(), "skills/B/SKILL.md", "---\nname: B\ndescription: Global skill\n---\nDOC_B")
	raw := "/goal 比较" + (contracts.PromptReference{Kind: "skill", ID: "A", Label: "A"}).Markdown() +
		"和" + (contracts.PromptReference{Kind: "skill", ID: "B", Label: "B"}).Markdown() + "的结果"
	sendGoal(t, core, raw)
	summary, err := core.Snapshot(context.Background())
	if err != nil || len(summary.Sessions) != 1 {
		t.Fatalf("goal session was not created: %+v, %v", summary.Sessions, err)
	}
	sessionID := summary.Sessions[0].ID
	state := waitSubagentState(t, core, func(s contracts.Snapshot) bool {
		return runsFinished(s) && len(s.Sessions) == 1 && s.Sessions[0].Goal != nil && s.Sessions[0].Goal.Status == contracts.GoalComplete
	}, sessionID)
	session := state.Sessions[0]
	if session.Goal.Objective != "比较A和B的结果" || calls.Load() != 2 {
		t.Fatalf("goal semantics changed: %+v", session.Goal)
	}
	state, err = core.Snapshot(context.Background(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if got := state.Messages[session.ID][0].Blocks[0].Text; got != raw {
		t.Fatalf("goal moved inline references: %q", got)
	}
}
