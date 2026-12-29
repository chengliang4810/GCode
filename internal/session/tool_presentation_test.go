package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/memory"
	"gcode/internal/model"
	"gcode/internal/remote/wire"
	"gcode/internal/transcript"
)

func TestToolPresentationDecodesReadableFieldsAndPreservesArguments(t *testing.T) {
	for _, test := range []struct {
		name, tool, args, command, summary string
	}{
		{"command", "shell", `{"command":"go test ./...","timeout":60}`, "go test ./...", "shell"},
		{"invalid", "shell", `{"command":`, "", "shell"},
		{"todo", "update_plan", `{"plan":[{"step":"one","status":"completed"},{"step":"two","status":"in_progress"}]}`, "", "1/2"},
		// 编号不当作名字：任务名由引擎按任务注册表补，这里只留编号字段。
		{"task output", "task_output", `{"task_id":"task-check","block":true}`, "", ""},
		{"task stop", "task_stop", `{"task_id":"task-check"}`, "", ""},
		{"goal", "get_goal", `{}`, "", ""},
		{"create goal", "create_goal", `{"objective":"  Verify the login fix\nRun the regression tests.  "}`, "", "Verify the login fix Run the regression tests."},
		{"invalid create goal", "create_goal", `{"objective":`, "", ""},
		{"agent", "subagent", `{"agent":"worker","task":"Check the controls"}`, "Check the controls", "worker"},
		{"batch", "subagent", `{"tasks":[{"agent":"worker","task":"Check controls"},{"agent":"explore","task":"Find tests"}]}`, "", "worker, explore"},
		{"fetch", "web_fetch", `{"url":"https://example.test/docs"}`, "", "https://example.test/docs"},
		{"web", "web_search", `{"query":"Go documentation"}`, "", "Go documentation"},
		{"mcp", "mcp__files__read_text", `{"path":"README.md"}`, "", "files: read_text"},
	} {
		t.Run(test.name, func(t *testing.T) {
			started := time.Now()
			call := model.Call{ID: "call", Name: test.tool, Arguments: test.args}
			got := NewToolCall(call, started)
			if got.Command != test.command || got.Summary != test.summary || got.Args != test.args {
				t.Fatalf("incorrect readable projection: %+v", got)
			}
			path := ""
			if test.name == "mcp" {
				path = "README.md"
			}
			if got.ID != call.ID || got.Path != path || got.StartedAt != started {
				t.Fatalf("lost call identity: %+v", got)
			}
		})
	}
}

func TestMemoryToolPresentationKeepsModelDataOutOfActivity(t *testing.T) {
	service, err := memory.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	session := contracts.Session{ID: "s", ProjectID: "project"}
	message := contracts.Message{ID: "message", SessionID: session.ID, Role: "assistant"}
	check := func() {
		t.Helper()
		state := contracts.Snapshot{Messages: map[string][]contracts.Message{session.ID: {message}}}
		shell, err := wire.ShellOf(state, 1, 1)
		if err != nil || len(shell.Messages[session.ID]) != 1 {
			t.Fatalf("shell snapshot: %v", err)
		}
		page, err := wire.MessagePageOf(state.Messages[session.ID], "", 1, session.ID, 1, 1)
		if err != nil || len(page.Messages) != 1 {
			t.Fatalf("message page: %v", err)
		}
		frame, err := new(wire.Encoder).Encode(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: session.ID, Message: &message})
		if err != nil {
			t.Fatal(err)
		}
		for _, projection := range []any{shell, page, frame} {
			data, err := json.Marshal(projection)
			if err != nil {
				t.Fatal(err)
			}
			text := string(data)
			if !strings.Contains(text, `"kind":"memory"`) || strings.Contains(text, "memory-") ||
				strings.Contains(text, "Atlas") || strings.Contains(text, "Borealis") || strings.Contains(text, "atlas") {
				t.Fatalf("%T lost the memory activity or exposed model data", projection)
			}
		}
	}
	run := func(action, text, args string) string {
		t.Helper()
		tool := service.Tool(session, model.Message{Role: "user", SourceText: text, UserInput: true}, nil)
		call := model.Call{ID: "call-" + action, Name: tool.Definition().Name, Arguments: args}
		started := time.Now()
		row := NewToolCall(call, started)
		ShowTool(&message, row, false)
		if row.Kind != contracts.ToolMemory || row.Summary != action || row.Args != "" || row.Status != "running" {
			t.Fatalf("incorrect running %s projection", action)
		}
		check()
		result, err := tool.Execute(t.Context(), "", json.RawMessage(call.Arguments))
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		ended := agent.ToolEnded{Call: call, Output: result.Text, Data: result.Data}
		if !FinishTool(&message, ended, started.Add(time.Second), nil) || row.Status != "completed" ||
			row.Args != "" || row.Output != "" || row.Summary != action || row.FinishedAt == nil {
			t.Fatalf("incorrect completed %s projection", action)
		}
		check()
		return result.Text
	}
	saved := run("remember", "请记住：首选渲染器是 Atlas", `{"action":"remember","content":"首选渲染器是 Atlas"}`)
	id := service.Snapshot().Entries[0].ID
	found := run("search", "查找渲染器", `{"action":"search","query":"atlas"}`)
	updated := run("update", "请更新记忆：首选渲染器是 Borealis", fmt.Sprintf(`{"action":"update","id":%q,"content":"首选渲染器是 Borealis"}`, id))
	forgotten := run("forget", "忘记我的渲染器", fmt.Sprintf(`{"action":"forget","id":%q}`, id))
	if !strings.Contains(found, "Atlas") || !strings.Contains(found, id) || !strings.Contains(saved, id) ||
		!strings.Contains(updated, id) || !strings.Contains(forgotten, id) {
		t.Fatal("memory results lost model-visible content or identifiers")
	}
}

func TestMemoryToolPresentationRejectsPrivateFieldsOnChangeAndFailure(t *testing.T) {
	for _, tc := range []struct{ name, args, action string }{
		{"incomplete", `{"action":"search","query":"private`, ""},
		{"unknown", `{"action":"private","summary":"private"}`, ""},
		{"rewritten", `{"action":"forget","id":"private","command":"private","path":"private"}`, "forget"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started := time.Now()
			var message contracts.Message
			call := model.Call{ID: "call", Name: "memory", Arguments: `{"action":"search","query":"private"}`}
			ShowTool(&message, NewToolCall(call, started), false)
			call.Arguments = tc.args
			ShowTool(&message, NewToolCall(call, started.Add(time.Second)), true)
			tool := message.Blocks[0].Tool
			if tool.StartedAt != started || tool.Summary != tc.action || tool.Args != "" || tool.Path != "" || tool.Command != "" {
				t.Fatal("rewritten memory arguments escaped the action filter")
			}
			event := agent.ToolEnded{Call: call, Output: "private", Err: errors.New("private")}
			if !FinishTool(&message, event, time.Now(), nil) || !tool.Failed() || tool.Output != "" {
				t.Fatal("failed memory activity must keep the failure state without the payload")
			}
		})
	}
}

func TestBuiltinToolInventoryHasReadableCategories(t *testing.T) {
	tools, taskSet := agent.NewToolSet(t.Context(), agent.RunToolOptions{})
	defer taskSet.Close()
	for _, tool := range tools {
		name := tool.Definition().Name
		if contracts.ToolKindFor(name) == contracts.ToolUnknown {
			t.Errorf("built-in tool %s has no presentation category", name)
		}
	}
	for _, name := range []string{"subagent", "get_goal", "update_goal", "create_goal", "update_plan", "memory"} {
		if contracts.ToolKindFor(name) == contracts.ToolUnknown {
			t.Errorf("host tool %s has no presentation category", name)
		}
	}
}

func TestHostToolInventoryHasReadableTitles(t *testing.T) {
	names := []string{"read_session", "memory"}
	for _, name := range names {
		call := NewToolCall(model.Call{Name: name, Arguments: "{}"}, time.Time{})
		label, _, _, ok := transcript.Title(contracts.Block{Tool: call})
		if !ok || label == "" || label == "Tool" || label == name {
			t.Errorf("host tool %s has no readable title: %q", name, label)
		}
	}
}

func TestGoalReadPresentationOwnsItsSnapshotAndEmptyGoal(t *testing.T) {
	goal := &contracts.SessionGoal{Objective: "Verify tools", Status: contracts.GoalActive, TokensUsed: 1000}
	tool := NewToolCall(model.Call{Name: "get_goal", Arguments: `{}`}, time.Now())
	tool.Output = "raw goal protocol"
	goalReadPresentation(tool, goal)
	goal.Objective, goal.TokensUsed = "later goal", 2000
	clone := contracts.CloneBlocks([]contracts.Block{{Tool: tool}})[0].Tool
	if tool.Summary != "Verify tools" || tool.Output != "" || tool.GoalSnapshot.Objective != "Verify tools" ||
		clone.GoalSnapshot.TokensUsed != 1000 {
		t.Fatalf("goal result changed with live goal: %+v", tool)
	}
	clone.GoalSnapshot.Objective = "subscriber edit"
	if tool.GoalSnapshot.Objective != "Verify tools" {
		t.Fatal("goal result clone aliases the authoritative snapshot")
	}
	empty := NewToolCall(model.Call{Name: "get_goal", Arguments: `{}`}, time.Now())
	empty.Output = `{"goal":null}`
	goalReadPresentation(empty, (*contracts.SessionGoal)(nil))
	if empty.GoalSnapshot != nil || empty.Output != "" {
		t.Fatal("empty goal still displays a protocol envelope")
	}
}

func TestTaskStopPresentationDistinguishesRequestedAndFinishedStops(t *testing.T) {
	for _, status := range []string{"stopping", "killed", "completed"} {
		t.Run(status, func(t *testing.T) {
			tool := NewToolCall(model.Call{Name: "task_stop", Arguments: `{"task_id":"task-check"}`}, time.Now())
			tool.Output = "raw task protocol"
			taskStopPresentation(tool, map[string]any{"status": status, "description": "Verify controls", "command": "go test ./..."})
			if tool.TaskStatus != status || tool.Summary != "Verify controls" || tool.Command != "go test ./..." || tool.Output != "" {
				t.Fatalf("lost stop result: %+v", tool)
			}
		})
	}
}

func TestTaskOutputPresentationPreservesUnstructuredErrors(t *testing.T) {
	tool := NewToolCall(model.Call{Name: "task_output", Arguments: `{"task_id":"expired"}`}, time.Now())
	tool.Output = "task not found"
	taskOutputPresentation(tool, map[string]any{"error": "task not found"})
	if tool.Output != "task not found" || tool.TaskID != "expired" {
		t.Fatalf("lost task lookup error: %+v", tool)
	}
}

// A read reports the window it actually returned, so a row can state it
// without the file's text reaching the transcript.
func TestReadLineCountFollowsTheTypedResult(t *testing.T) {
	text := map[string]any{"type": "text", "file": map[string]any{"numLines": 80, "startLine": 1, "totalLines": 120}}
	rewritten := map[string]any{"type": "text", "file": map[string]any{"numLines": float64(3)}}
	for _, test := range []struct {
		name string
		data any
		want int
	}{
		{"typed text read", text, 80},
		{"hook rewrite", rewritten, 3},
		{"image read", map[string]any{"type": "image", "file": map[string]any{"numLines": 9}}, 0},
		{"replaced result", "plain text", 0},
		{"no result", nil, 0},
		{"negative window", map[string]any{"type": "text", "file": map[string]any{"numLines": -1}}, 0},
	} {
		if got := readLineCount(test.data); got != test.want {
			t.Fatalf("%s: readLineCount = %d, want %d", test.name, got, test.want)
		}
	}
}

func TestQuestionCancellationIsNotAToolFailure(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status string
		errors int
	}{
		{fmt.Errorf("question stopped: %w", context.Canceled), "interrupted", 0},
		{errors.New("invalid question"), "failed", 1},
	} {
		call := model.Call{ID: "input", Name: "request_user_input"}
		tool := &contracts.ToolCall{ID: call.ID, Name: call.Name, Status: "running"}
		m := contracts.Message{Role: "assistant", Blocks: []contracts.Block{{ID: call.ID, Kind: "tool", Tool: tool}}}
		end := agent.ToolEnded{Call: call, Err: tc.err, Output: tc.err.Error()}
		if !FinishTool(&m, end, time.Now(), nil) || tool.Status != tc.status || tool.FinishedAt == nil {
			t.Fatalf("tool: %+v", tool)
		}
		for _, compact := range []bool{true, false} {
			rows := transcript.LayoutRows(m, compact)
			if len(rows) != tc.errors || tc.errors == 1 && (rows[0].Block == nil || rows[0].Block.Text != end.Output) {
				t.Fatalf("compact=%v rows=%+v", compact, rows)
			}
		}
	}
}
