package host

import (
	"encoding/json"
	sessions "gcode/internal/session"
	"testing"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func toolRow(t *testing.T, core *Host, name, arguments string) *contracts.ToolCall {
	t.Helper()
	core.runs = map[string]*sessions.Execution{"session": {ID: "run"}}
	call := model.Call{ID: "call", Name: name, Arguments: arguments}
	for _, event := range []agent.Event{
		agent.MessageStarted{},
		agent.ToolStarted{Call: call},
	} {
		if err := core.applyAgentEvent("session", "run", event); err != nil {
			t.Fatal(err)
		}
	}
	messages := core.state.Messages["session"]
	last := messages[len(messages)-1]
	return last.Blocks[len(last.Blocks)-1].Tool
}

func TestToolRowNamesTheSubagentTaskInsteadOfItsID(t *testing.T) {
	core := &Host{state: contracts.Snapshot{
		Messages: map[string][]contracts.Message{},
		Sessions: []contracts.Session{{ID: "task-check", ParentSessionID: "session", Title: "Verify controls"}},
	}}
	tool := toolRow(t, core, "task_output", `{"task_id":"task-check","block":true}`)
	if tool.TaskID != "task-check" || tool.Summary != "Verify controls" {
		t.Fatalf("the row must name the task, not its id: %+v", tool)
	}
}

func TestToolRowNamesTheBackgroundCommandInsteadOfItsID(t *testing.T) {
	core := &Host{state: contracts.Snapshot{Messages: map[string][]contracts.Message{}}}
	tools, tasks := agent.NewToolSet(t.Context(), agent.RunToolOptions{})
	defer tasks.Close()
	core.sessionTools = map[string]*sessionToolSet{"session": {tasks: tasks}}
	for _, cmd := range tools {
		if cmd.Definition().Name == "shell" {
			if _, err := cmd.Execute(t.Context(), t.TempDir(), json.RawMessage(`{"command":"echo ready","description":"Background check","run_in_background":true}`)); err != nil {
				t.Fatal(err)
			}
		}
	}
	rows := tasks.List()
	if len(rows) != 1 {
		t.Fatalf("background tasks: %+v", rows)
	}
	tool := toolRow(t, core, "task_status", `{"task_id":"`+rows[0].ID+`"}`)
	if tool.Kind != contracts.ToolTaskStatus || tool.TaskID != rows[0].ID || tool.Summary != "Background check" {
		t.Fatalf("the row must name the background command: %+v", tool)
	}
}

func TestToolRowKeepsTheActionWhenTheTaskHasNoName(t *testing.T) {
	core := &Host{state: contracts.Snapshot{Messages: map[string][]contracts.Message{}}}
	tool := toolRow(t, core, "task_stop", `{"task_id":"task-missing"}`)
	if tool.TaskID != "task-missing" || tool.Summary != "" {
		t.Fatalf("an unknown task must not lend its id to the row: %+v", tool)
	}
}

func TestToolRowHidesTaskNamesFromOtherSessions(t *testing.T) {
	core := &Host{state: contracts.Snapshot{
		Messages: map[string][]contracts.Message{},
		Sessions: []contracts.Session{{ID: "task-other", ParentSessionID: "other", Title: "Private task"}},
	}}
	tool := toolRow(t, core, "task_output", "{\"task_id\":\"task-other\"}")
	if tool.Summary != "" {
		t.Fatalf("unrelated session leaked a task name: %s", tool.Summary)
	}
}
