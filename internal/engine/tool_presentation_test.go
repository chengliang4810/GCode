package engine

import (
	sessions "gcode/internal/session"
	"path/filepath"
	"testing"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestToolPresentationKeepsMCPDisplayNamesAndUpdatedInputs(t *testing.T) {
	dir := t.TempDir()
	core := &Engine{state: contracts.Snapshot{Sessions: []contracts.Session{{ID: "session", CWD: dir}}, Messages: map[string][]contracts.Message{}}}
	call := model.Call{ID: "mcp-call", Name: "mcp__plugin_files_service__read_text", Arguments: `{"path":"first.md"}`}
	core.runs = map[string]*sessions.Execution{"session": {ID: "run"}}
	for _, event := range []agent.Event{
		agent.MessageStarted{},
		agent.ToolStarted{Call: call, DisplayName: "文件服务: 读取文本"},
		agent.ToolInputChanged{Call: model.Call{ID: call.ID, Name: call.Name, Arguments: `{"path":"second.md"}`}},
	} {
		if err := core.applyAgentEvent("session", "run", event); err != nil {
			t.Fatal(err)
		}
	}
	got := core.state.Messages["session"][0].Blocks[0].Tool
	if got.Kind != contracts.ToolMCP || got.Summary != "文件服务: 读取文本" ||
		got.Path != filepath.Join(dir, "second.md") || got.Args != `{"path":"second.md"}` {
		t.Fatalf("hook input change lost display metadata: %+v", got)
	}
}

func TestTaskOutputPresentationFollowsCommandAndSubagentResults(t *testing.T) {
	for _, test := range []struct {
		name, status, output, description, command string
		nested                                     bool
		code                                       any
	}{
		{"completed command", "completed", "ok desktop\n", "Verify desktop controls", "go test ./internal/desktop", true, 0},
		{"failed command", "failed", "assertion failed\n", "", "go test ./...", true, float64(1)},
		{"running command", "running", "first line\n", "Compile desktop", "go build ./cmd/gcode", true, nil},
		{"stopped command", "killed", "", "Cancelled build", "go build ./...", true, 137},
		{"completed subagent", "completed", "Found the layout entry point.", "Investigate layout", "", false, nil},
		{"running subagent", "running", "", "", "", false, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			core := &Engine{state: contracts.Snapshot{Messages: map[string][]contracts.Message{}}}
			call := model.Call{ID: "call", Name: "task_output", Arguments: `{"task_id":"task-check","block":true}`}
			task := map[string]any{
				"task_id": "task-check", "status": test.status, "output": test.output,
				"description": test.description, "command": test.command, "exit_code": test.code,
			}
			data := task
			if test.nested {
				data = map[string]any{"retrieval_status": "success", "task": task}
			}
			core.runs = map[string]*sessions.Execution{"session": {ID: "run"}}
			for _, event := range []agent.Event{
				agent.MessageStarted{},
				agent.ToolStarted{Call: call},
				agent.ToolEnded{Call: call, Data: data, Output: "raw protocol envelope"},
			} {
				if err := core.applyAgentEvent("session", "run", event); err != nil {
					t.Fatal(err)
				}
			}
			got := core.state.Messages["session"][0].Blocks[0].Tool
			wantSummary := ""
			if test.command != "" {
				wantSummary = test.command
			}
			if test.description != "" {
				wantSummary = test.description
			}
			if got.Kind != contracts.ToolTaskOutput || got.TaskID != "task-check" ||
				got.TaskStatus != test.status || got.Output != test.output ||
				got.Summary != wantSummary || got.Command != test.command || got.Args != call.Arguments {
				t.Fatalf("lost task result projection: %+v", got)
			}
			if got.Status != "completed" || got.IsError {
				t.Fatal("task state was confused with retrieval state")
			}
			if (got.ExitCode != nil) != (test.code != nil) {
				t.Fatal("lost exit code presence")
			}
			if test.status == "failed" && !got.Failed() {
				t.Fatal("failed command result looks successful")
			}
		})
	}
}
