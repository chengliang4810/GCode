package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

// workflowToolSet 取一个会话当前的工具集。
func workflowToolSet(t *testing.T, core *Engine) []agent.Tool {
	t.Helper()
	core.mu.Lock()
	session := core.state.Sessions[0]
	core.mu.Unlock()
	tools, err := core.sessionRuntimeTools(session, "")
	if err != nil {
		t.Fatal(err)
	}
	return tools
}

// toolData 取出工具结果的类型化载荷。
func toolData(t *testing.T, out model.ToolOutput) map[string]any {
	t.Helper()
	data, ok := out.Data.(map[string]any)
	if !ok {
		t.Fatalf("the tool returned %#v", out.Data)
	}
	return data
}

// hasWorkflowTool 报告工具集里有没有某个工具。
func hasWorkflowTool(tools []agent.Tool, name string) bool {
	for _, tool := range tools {
		if tool.Definition().Name == name {
			return true
		}
	}
	return false
}

// activateWorkflowSession 打开会话的工作流能力。
func activateWorkflowSession(t *testing.T, core *Engine) {
	t.Helper()
	core.mu.Lock()
	defer core.mu.Unlock()
	core.state.Sessions[0].WorkflowActivated = true
}

func TestWorkflowToolsFollowTheSessionMode(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.Execute(context.Background(), contracts.Command{Kind: "session.create"}); err != nil {
		t.Fatal(err)
	}
	tools := workflowToolSet(t, core)
	if hasWorkflowTool(tools, "CreateWorkflow") {
		t.Fatal("the on-demand mode waits for the user before offering workflow tools")
	}
	activateWorkflowSession(t, core)
	tools = workflowToolSet(t, core)
	for _, name := range workflowToolNames {
		if !hasWorkflowTool(tools, name) {
			t.Fatalf("an activated session is missing the %s tool", name)
		}
	}
}

func TestWorkflowCreateReportsDiagnosticsWithoutStartingAnything(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.Execute(context.Background(), contracts.Command{Kind: "session.create"}); err != nil {
		t.Fatal(err)
	}
	activateWorkflowSession(t, core)
	tools := workflowToolSet(t, core)
	out := callSessionTestTool(t, tools, "EvalWorkflowSnippet", map[string]any{"script": `{"phases":[{"id":"a","edges":[{"to":"nowhere"}]}]}`})
	if toolData(t, out)["ok"] != false {
		t.Fatalf("a broken script must not report success: %#v", out.Data)
	}
	diagnostics, _ := toolData(t, out)["diagnostics"].([]contracts.WorkflowDiagnostic)
	if len(diagnostics) == 0 {
		t.Fatal("the broken script reports diagnostics")
	}
	out = callSessionTestTool(t, tools, "CreateWorkflow", map[string]any{"script": `{"phases":[]}`})
	if toolData(t, out)["ok"] != false {
		t.Fatalf("a broken script must not report success: %#v", out.Data)
	}
	core.mu.Lock()
	runs := len(core.state.WorkflowRuns)
	core.mu.Unlock()
	if runs != 0 {
		t.Fatal("a broken script starts nothing")
	}
}

func TestWorkflowCreateStartsWithoutUserConfirmation(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	ctx := context.Background()
	if err := core.Execute(ctx, contracts.Command{Kind: "session.create"}); err != nil {
		t.Fatal(err)
	}
	activateWorkflowSession(t, core)
	tools := workflowToolSet(t, core)
	create := sessionTestTool(t, tools, "CreateWorkflow")
	raw, err := json.Marshal(map[string]any{
		"name":        "审查并验证改动",
		"concurrency": 3,
		"script":      `{"name":"script-name","concurrency":9,"phases":[{"id":"a","name":"A"},{"id":"b","name":"B"}]}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan model.ToolOutput, 1)
	go func() {
		out, err := create.Execute(ctx, "", raw)
		if err != nil {
			t.Errorf("create workflow: %v", err)
		}
		results <- out
	}()
	var launch struct {
		RunID       string                         `json:"run_id"`
		SessionID   string                         `json:"session_id"`
		Name        string                         `json:"name"`
		Concurrency int                            `json:"concurrency"`
		Diagnostics []contracts.WorkflowDiagnostic `json:"diagnostics"`
	}
	select {
	case out := <-results:
		if err := json.Unmarshal([]byte(out.Text), &launch); err != nil ||
			launch.RunID == "" || launch.SessionID == "" || launch.Name != "审查并验证改动" ||
			launch.Concurrency != 3 || len(launch.Diagnostics) != 1 {
			t.Fatalf("wrong model-visible launch result: %s (%v)", out.Text, err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the tool did not start the run without user input")
	}
	state := waitWorkflowState(t, core, func(state contracts.Snapshot) bool {
		return len(state.WorkflowRuns) == 1 && state.WorkflowRuns[0].Status == contracts.WorkflowStatusCompleted
	})
	if len(state.WorkflowRuns[0].Phases) != 2 {
		t.Fatalf("the run keeps both stations: %+v", state.WorkflowRuns[0].Phases)
	}
	list := callSessionTestTool(t, tools, "ListWorkflowRuns", map[string]any{"session_id": launch.SessionID, "limit": 1})
	if !strings.Contains(list.Text, `"run_id":"`+launch.RunID+`"`) {
		t.Fatalf("the model cannot recover its run ID from the list: %s", list.Text)
	}
	empty := callSessionTestTool(t, tools, "ListWorkflowRuns", map[string]any{"session_id": "different-session"})
	if empty.Text != `{"runs":[]}` {
		t.Fatalf("the list ignored the session filter: %s", empty.Text)
	}
	detail := callSessionTestTool(t, tools, "GetWorkflowRun", map[string]any{"run_id": launch.RunID})
	if !strings.Contains(detail.Text, `"run_id":"`+launch.RunID+`"`) {
		t.Fatalf("the launch ID could not be used for a detail lookup: %s", detail.Text)
	}
	get := sessionTestTool(t, tools, "GetWorkflowRun")
	_, err = get.Execute(ctx, "", json.RawMessage(`{"run_id":"script-name"}`))
	if err == nil || !strings.Contains(err.Error(), `"script-name"`) ||
		!strings.Contains(err.Error(), "ListWorkflowRuns") || !strings.Contains(err.Error(), launch.SessionID) {
		t.Fatalf("invalid ID did not provide a recovery path: %v", err)
	}
	revised := callSessionTestTool(t, tools, "AmendWorkflow", map[string]any{
		"run_id": launch.RunID, "script": `{"name":"复核结果","phases":[{"id":"review","name":"复核"}]}`,
	})
	if !strings.Contains(revised.Text, `"previous_run_id":"`+launch.RunID+`"`) ||
		!strings.Contains(revised.Text, `"run_id":"`) || strings.Contains(revised.Text, `"run_id":"`+launch.RunID+`"`) {
		t.Fatalf("the successor identity is missing or reused: %s", revised.Text)
	}
}

func TestWorkflowSaveAndListDefinitions(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.Execute(context.Background(), contracts.Command{Kind: "session.create"}); err != nil {
		t.Fatal(err)
	}
	activateWorkflowSession(t, core)
	tools := workflowToolSet(t, core)
	out := callSessionTestTool(t, tools, "SaveWorkflow", map[string]any{
		"name": "review-flow", "scope": "global", "description": "Review a change",
		"script": `{"name":"Review","phases":[{"id":"a","name":"A","instances":[{"id":"reader","name":"Reader"}]}]}`,
	})
	if toolData(t, out)["name"] != "review-flow" {
		t.Fatalf("the definition was saved: %#v", out.Data)
	}
	out = callSessionTestTool(t, tools, "ListSavedWorkflows", map[string]any{})
	definitions, _ := toolData(t, out)["workflows"].([]map[string]any)
	if len(definitions) != 1 || definitions[0]["name"] != "review-flow" {
		t.Fatalf("the saved definition is listed: %#v", out.Data)
	}
	if definitions[0]["phases"] != 1 {
		t.Fatalf("the definition reports its phase count: %#v", definitions[0])
	}
	if !strings.Contains(out.Text, `"name":"review-flow"`) || !strings.Contains(out.Text, `"id":"`) {
		t.Fatalf("the model cannot see the saved definition: %s", out.Text)
	}
}

func TestWorkflowArgumentsAreValidatedAgainstTheDeclaration(t *testing.T) {
	if _, err := workflowArgValues([]contracts.WorkflowArgument{{Name: "count", Type: "number"}}, map[string]string{"count": "many"}); err == nil {
		t.Fatal("a number argument must be a number")
	}
	if _, err := workflowArgValues([]contracts.WorkflowArgument{{Name: "count", Type: "number"}}, map[string]string{"count": "Inf"}); err == nil {
		t.Fatal("a number argument must be finite")
	}
	if _, err := workflowArgValues([]contracts.WorkflowArgument{{Name: "payload", Type: "json"}}, map[string]string{"payload": "{"}); err == nil {
		t.Fatal("a json argument must parse")
	}
	if _, err := workflowArgValues([]contracts.WorkflowArgument{{Name: "flag", Type: "boolean"}}, map[string]string{"flag": "yes"}); err == nil {
		t.Fatal("a boolean argument must be true or false")
	}
	if _, err := workflowArgValues([]contracts.WorkflowArgument{{Name: "target", Type: "string"}}, map[string]string{"other": "x"}); err == nil {
		t.Fatal("an unknown argument is rejected")
	}
	if _, err := workflowArgValues([]contracts.WorkflowArgument{{Name: "target", Type: "string", Required: true}}, nil); err == nil {
		t.Fatal("a required argument must be provided")
	}
	values, err := workflowArgValues([]contracts.WorkflowArgument{{Name: "target", Type: "string"}, {Name: "count", Type: "number"}}, map[string]string{"target": "docs", "count": ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(values) != 1 || values[0].Name != "target" {
		t.Fatalf("an empty number is not passed: %#v", values)
	}
}
