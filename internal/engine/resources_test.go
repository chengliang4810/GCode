package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestPromptReferencesResolveHostResources(t *testing.T) {
	core, root := resourceCore(t)
	skill := contracts.UserSkill{ID: "docs", Name: "文档", Content: "PRIVATE SKILL INSTRUCTIONS", Enabled: true}
	command := contracts.UserCommand{ID: "review", Name: "review", Content: "Review $ARGUMENTS", Enabled: true}
	saveResource(t, core, "resource.skill.save", &contracts.ResourceInput{Skill: &skill})
	saveResource(t, core, "resource.command.save", &contracts.ResourceInput{Command: &command})
	saveResource(t, core, "resource.mcp.save", &contracts.ResourceInput{MCP: &contracts.MCPServerInput{ID: "tools", Name: "tools", Transport: "stdio", Command: "unstarted-test-command", Enabled: true}})
	ref := contracts.PromptReference{Kind: "skill", ID: "docs", Label: "文档"}
	mcp := contracts.PromptReference{Kind: "mcp", ID: "tools", Label: "工具"}
	leading, err := expandPrompt(root, "", ref.Markdown()+" task")
	if err != nil || leading != skill.Content+"\n\ntask" {
		t.Fatalf("leading skill command expansion: %q %v", leading, err)
	}
	prompt, err := expandPrompt(root, "", "/review task "+ref.Markdown()+" "+ref.Markdown()+" "+mcp.Markdown())
	if err != nil || !strings.HasPrefix(prompt, "Review task ") || strings.Count(prompt, skill.Content) != 1 || !strings.Contains(prompt, "MCP server tools") || strings.Contains(prompt, "gcode://") {
		t.Fatalf("resource expansion: %q %v", prompt, err)
	}
	if err := core.Execute(context.Background(), contracts.Command{Kind: "resource.skill.toggle", ID: "docs", Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if _, err := expandPrompt(root, "", ref.Markdown()); err == nil {
		t.Fatal("disabled skill remained invocable")
	}
	err = core.Execute(context.Background(), contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{Text: "/goal build " + ref.Markdown()}})
	if err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("goal path bypassed resource validation: %v", err)
	}
	if _, err := expandPrompt(root, "", (contracts.PromptReference{Kind: "mcp", ID: "missing", Label: "fake"}).Markdown()); err == nil {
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
		prompt, err := expandPrompt(root, cwd, text)
		if err != nil || prompt != text {
			t.Fatalf("path-like prompt %q = %q, %v", text, prompt, err)
		}
		prepared, err := (&Engine{}).prepareRuntimeInput(
			context.Background(),
			model.Message{Role: "user", Text: text, SourceText: text},
			contracts.Session{ID: "test", CWD: cwd}, &activeRun{id: "test-run"}, runtimeResources{}, nil, nil,
		)
		if err != nil || prepared.Text != text {
			t.Fatalf("path-like prompt %q reached the run worker as %q, %v", text, prepared.Text, err)
		}
	}
}

func TestPromptRegisteredCommandStillExpands(t *testing.T) {
	core, root := resourceCore(t)
	command := contracts.UserCommand{ID: "review", Name: "review", Content: "Review $ARGUMENTS", Enabled: true}
	saveResource(t, core, "resource.command.save", &contracts.ResourceInput{Command: &command})
	if prompt, err := expandPrompt(root, "", "/review these changes"); err != nil || prompt != "Review these changes" {
		t.Fatalf("registered command = %q, %v", prompt, err)
	}
}

func TestPromptMentionAddsFilePluginAndSessionMetadata(t *testing.T) {
	core, _ := resourceCore(t)
	if err := core.Execute(context.Background(), contracts.Command{Kind: "session.create"}); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	defer core.mu.Unlock()
	session := core.state.Sessions[0]
	wasLoaded := core.loadedSessions[session.ID]
	core.state.Messages[session.ID] = []contracts.Message{
		{Role: "user", Blocks: []contracts.Block{{Kind: "text", Text: "Previous question"}}},
		{Role: "assistant", Blocks: []contracts.Block{{Kind: "text", Text: "Previous decision"}, {Kind: "tool", Text: "hidden tool output"}}},
		{Role: "assistant", Streaming: true, Blocks: []contracts.Block{{Kind: "text", Text: "unfinished draft"}}},
	}
	file := contracts.PromptReference{Kind: "file", ID: "docs/design notes.md", Label: "Design notes"}
	plugin := contracts.PromptReference{Kind: "plugin", ID: "docs@market", Label: "Docs"}
	conversation := contracts.PromptReference{Kind: "session", ID: session.ID, Label: session.Title}
	raw := "Continue with " + file.Markdown() + " " + plugin.Markdown() + " " + conversation.Markdown() + " " + conversation.Markdown()
	prompt, err := core.expandPromptLocked("", raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Referenced workspace file: docs/design notes.md", "installed plugin docs@market", "Referenced session: id=", "ReadSession"} {
		if strings.Count(prompt, want) != 1 {
			t.Fatalf("expected one occurrence of %q in %q", want, prompt)
		}
	}
	if !strings.Contains(prompt, "name="+strconv.Quote(session.Title)) ||
		!strings.Contains(prompt, "host working directory="+strconv.Quote(session.CWD)) ||
		core.loadedSessions[session.ID] != wasLoaded {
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
	prompt, err := expandPrompt(root, "", ref.Markdown()+" task")
	if err != nil || !strings.Contains(prompt, "AGENTS.md") || !strings.HasSuffix(prompt, "task") {
		t.Fatalf("init did not execute: %q %v", prompt, err)
	}
	inline, err := expandPrompt(root, "", "你好 "+ref.Markdown())
	if err != nil || inline != "你好 /init" {
		t.Fatalf("inline token executed a command: %q %v", inline, err)
	}
	if err := validateUserCommand(contracts.UserCommand{ID: "init", Name: "init", Content: "shadow builtin"}); err == nil {
		t.Fatal("builtin could be shadowed")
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
	if err := core.startQueuedUserLocked(session.ID, queued, nil); err != nil {
		t.Fatal(err)
	}
	messages := core.history[session.ID]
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
	if err := core.Execute(ctx, contracts.Command{Kind: "session.create"}); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := core.Snapshot(ctx)
	err := core.Execute(ctx, contracts.Command{
		Kind: "goal.set", SessionID: snapshot.Sessions[0].ID,
		Goal: &contracts.GoalInput{Objective: "Build the project", References: []contracts.PromptReference{{Kind: "skill", ID: "../ghost", Label: "invalid"}}},
	})
	if err == nil || !strings.Contains(err.Error(), "invalid goal resource") {
		t.Fatalf("structured reference bypassed validation: %v", err)
	}
}

func TestGoalPreservesInlineReferencesAndExecutionInstructions(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		if isGoalVerification(body) {
			goalVerdictResponse(w, model.Chat, `{"passed":true,"reason":"The requested comparison was completed."}`, true)
			return
		}
		payload, _ := json.Marshal(body)
		if !strings.Contains(string(payload), "DOC_A") || !strings.Contains(string(payload), "DOC_B") {
			t.Error("goal executor lost selected skill instructions")
		}
		goalResponse(w, model.Chat, "Comparison completed.", nil, true)
	}))
	for _, id := range []string{"A", "B"} {
		saveResource(t, core, "resource.skill.save", &contracts.ResourceInput{Skill: &contracts.UserSkill{ID: id, Name: id, Content: "DOC_" + id, Enabled: true}})
	}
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
	if session.Goal.Objective != "比较A和B的结果" || !strings.Contains(session.Goal.Instructions, "DOC_A") {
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
