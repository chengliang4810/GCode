package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func ownedTool(t *testing.T, tools []Tool, name string) Tool {
	t.Helper()
	for _, tool := range tools {
		if tool.Definition().Name == name {
			return tool
		}
	}
	t.Fatalf("missing tool %s", name)
	return nil
}
func executeOwned(t *testing.T, tool Tool, args map[string]any) modelOutput {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	out, err := tool.Execute(t.Context(), t.TempDir(), raw)
	if err != nil {
		t.Fatal(err)
	}
	return modelOutput{out.Text, out.Data}
}

type modelOutput struct {
	Text string
	Data any
}

func TestRunShellPublishesBackgroundOnlyWithAnOwner(t *testing.T) {
	base := ownedTool(t, CoreTools(), "shell")
	tools, cleanup, _ := RunToolSetWithTasks(t.Context(), RunToolOptions{Shell: "bash"})
	defer cleanup()
	for index, tool := range []Tool{base, ownedTool(t, tools, "shell")} {
		schema := tool.Definition().Parameters
		properties := schema["properties"].(map[string]any)
		_, ok := properties["run_in_background"]
		if ok != (index == 1) {
			t.Fatalf("invalid background schema: %+v", schema)
		}
		if fields := schema["required"].([]string); len(fields) != 1 || fields[0] != "command" {
			t.Fatalf("required fields=%v", fields)
		}
	}
	if _, err := base.Execute(t.Context(), t.TempDir(), json.RawMessage(`{"command":"echo hello","run_in_background":true}`)); err == nil {
		t.Fatal("standalone tool accepted a detached command")
	}
}

func TestBackgroundShellSelectionIsPerTurn(t *testing.T) {
	root := t.TempDir()
	firstFile := filepath.Join(root, "first.sh")
	secondFile := filepath.Join(root, "second.sh")
	for file, value := range map[string]string{firstFile: "old", secondFile: "new"} {
		if err := os.WriteFile(file, []byte("export GCODE_TEST_TURN="+value+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	environment := map[string]string{"GCODE_TEST_SESSION": "session"}
	first, cleanup, owner := RunToolSetWithTasks(t.Context(), RunToolOptions{Shell: "bash", Env: environment, EnvFile: firstFile})
	defer cleanup()
	environment["GCODE_TEST_SESSION"] = "mutated"
	original := ownedTool(t, first, "shell")
	raw, _ := json.Marshal(map[string]any{"command": `while [[ ! -f complete ]]; do sleep 0.02; done; printf '%s:%s' "$GCODE_TEST_SESSION" "$GCODE_TEST_TURN"`, "run_in_background": true})
	started, err := original.Execute(t.Context(), root, raw)
	if err != nil {
		t.Fatal(err)
	}
	id := started.Data.(map[string]any)["backgroundTaskId"].(string)
	second := owner.ToolsForShell("bash", secondFile)
	third := owner.ToolsForShell("powershell", firstFile)
	if _, pwsh := exec.LookPath("pwsh"); pwsh == nil || DefaultShell() == "powershell" {
		out := executeOwned(t, ownedTool(t, third, "shell"), map[string]any{"command": `[Console]::Write("$env:GCODE_TEST_SESSION|$env:GCODE_SESSION_ENV_FILE|$env:GCODE_TEST_TURN")`})
		if out.Text != "session||" {
			t.Fatalf("PowerShell inherited Bash state: %q", out.Text)
		}
	}
	for _, tc := range []struct {
		tools []Tool
		want  string
	}{{first, "old"}, {second, "new"}, {owner.ToolsForShell("bash", ""), ""}} {
		out := executeOwned(t, ownedTool(t, tc.tools, "shell"), map[string]any{"command": `printf '%s:%s' "$GCODE_TEST_SESSION" "$GCODE_TEST_TURN"`})
		if out.Text != "session:"+tc.want {
			t.Fatalf("turn expected %q, got %q", tc.want, out.Text)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "complete"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	result := executeOwned(t, ownedTool(t, third, "task_output"), map[string]any{"task_id": id, "timeout": 10})
	task := result.Data.(map[string]any)["task"].(map[string]any)
	if task["output"] != "session:old" || task["status"] != "completed" || len(owner.List()) != 1 {
		t.Fatalf("previous task: %s", result.Text)
	}
}

func TestShellRejectsLongForegroundSleep(t *testing.T) {
	t.Setenv("GCODE_DISABLE_AUTO_BACKGROUND_TASKS", "")
	for _, c := range []struct{ shell, command string }{
		{"bash", "sleep 25"},
		{"bash", " sleep 25.5 && echo ready"},
		{"powershell", "Start-Sleep -Seconds 25; echo ready"},
		{"powershell", "sleep -ms 25000"},
	} {
		tools, cleanup, _ := RunToolSetWithTasks(t.Context(), RunToolOptions{Shell: c.shell})
		raw, _ := json.Marshal(map[string]string{"command": c.command})
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		_, err := ownedTool(t, tools, "shell").Execute(ctx, t.TempDir(), raw)
		cancel()
		cleanup()
		if err == nil || !strings.Contains(err.Error(), "run_in_background") {
			t.Fatalf("command %q: %v", c.command, err)
		}
	}
	for _, command := range []string{"sleep 24.999", "printf 'sleep 25'", "echo started; sleep 30", "sleep $SECONDS"} {
		if longForegroundSleep("bash", command) {
			t.Fatalf("blocked %q", command)
		}
	}
}

func TestBackgroundCompletionPublishedOnce(t *testing.T) {
	completed := make(chan contracts.BackgroundTask, 4)
	tools, cleanup, owner := RunToolSetWithTasks(t.Context(), RunToolOptions{Shell: "bash", TaskCompleted: func(task contracts.BackgroundTask, _ string) { completed <- task }})
	defer cleanup()
	shell := ownedTool(t, tools, "shell")
	executeOwned(t, shell, map[string]any{"command": "printf foreground"})
	for _, c := range []struct {
		command, status string
		exit            int
	}{
		{"printf ready", "completed", 0},
		{"exit 7", "failed", 7},
	} {
		out := executeOwned(t, shell, map[string]any{"command": c.command, "run_in_background": true})
		id := out.Data.(map[string]any)["backgroundTaskId"].(string)
		select {
		case task := <-completed:
			if task.ID != id || task.Status != c.status || task.ExitCode != c.exit || task.Title != c.command || task.FinishedAt.Before(task.StartedAt) {
				t.Fatalf("unexpected completion: %+v; list=%+v", task, owner.List())
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("completion not delivered: %s", id)
		}
	}
	cleanup()
	if len(completed) != 0 {
		t.Fatalf("duplicate notifications: %d", len(completed))
	}
}

func TestBackgroundTaskRunsAndCanBeRetrieved(t *testing.T) {
	tools, cleanup, _ := RunToolSetWithTasks(t.Context(), RunToolOptions{Shell: "bash"})
	defer cleanup()
	out := executeOwned(t, ownedTool(t, tools, "shell"), map[string]any{"description": "Run test command", "command": "sleep 0.1; printf 'background result'; printf 'warning' >&2", "run_in_background": true})
	id := out.Data.(map[string]any)["backgroundTaskId"].(string)
	result := executeOwned(t, ownedTool(t, tools, "task_output"), map[string]any{"task_id": id, "block": true, "timeout": 10})
	data := result.Data.(map[string]any)
	task := data["task"].(map[string]any)
	if data["retrieval_status"] != "success" || task["status"] != "completed" || task["exit_code"] != 0 || !strings.Contains(task["output"].(string), "background result") {
		t.Fatalf("bad task result: %s", result.Text)
	}
	output := ownedTool(t, tools, "task_output")
	for range 64 {
		polled := executeOwned(t, output, map[string]any{"task_id": id, "timeout": 0})
		if polled.Data.(map[string]any)["retrieval_status"] != "success" {
			t.Fatalf("zero-wait poll of a completed task: %s", polled.Text)
		}
	}
}

func TestShellAutomaticallyContinuesAfterForegroundTimeout(t *testing.T) {
	t.Setenv("GCODE_DISABLE_AUTO_BACKGROUND_TASKS", "")
	root := t.TempDir()
	completed := make(chan contracts.BackgroundTask, 1)
	tools, cleanup, tasks := RunToolSetWithTasks(t.Context(), RunToolOptions{Shell: "bash", TaskCompleted: func(task contracts.BackgroundTask, _ string) { completed <- task }})
	defer cleanup()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	out, err := ownedTool(t, tools, "shell").Execute(ctx, root, json.RawMessage(`{"description":"Wait for a file","command":"printf 'before '; while [[ ! -f release ]]; do sleep 0.05; done; printf after","timeout":0.05}`))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := out.Data.(map[string]any)["backgroundTaskId"].(string)
	if got := tasks.List(); id == "" || len(got) != 1 || got[0].ID != id || got[0].Status != "running" {
		t.Fatalf("missing running task %q: %+v", id, got)
	}
	cancel()
	if err := os.WriteFile(filepath.Join(root, "release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	result := executeOwned(t, ownedTool(t, tools, "task_output"), map[string]any{"task_id": id, "timeout": 10})
	task := result.Data.(map[string]any)["task"].(map[string]any)
	if task["status"] != "completed" || task["output"] != "before after" {
		t.Fatalf("unexpected task result: %s", result.Text)
	}
	cleanup()
	select {
	case event := <-completed:
		if event.ID != id || event.Status != "completed" || event.Title != "Wait for a file" {
			t.Fatalf("event=%+v", event)
		}
	default:
		t.Fatal("promoted command did not notify on completion")
	}
}

func TestShellForegroundTimeoutWithAutomaticBackgroundDisabled(t *testing.T) {
	t.Setenv("GCODE_DISABLE_AUTO_BACKGROUND_TASKS", "1")
	tools, cleanup, tasks := RunToolSetWithTasks(t.Context(), RunToolOptions{Shell: "bash"})
	defer cleanup()
	_, err := ownedTool(t, tools, "shell").Execute(t.Context(), t.TempDir(), json.RawMessage(`{"description":"Wait","command":"sleep 30","timeout":0.05}`))
	if !errors.Is(err, context.DeadlineExceeded) || len(tasks.List()) != 0 {
		t.Fatalf("expected a foreground timeout with no background task, got %v", err)
	}
}

func TestBackgroundTaskPreservesCompleteOutputBeyondMemoryLimit(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "background-output.txt")
	tools, cleanup, _ := RunToolSetWithTasks(t.Context(), RunToolOptions{Shell: "bash",
		OpenOutput: func() (io.WriteCloser, string, error) {
			file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			return file, path, err
		},
	})
	defer cleanup()
	started := executeOwned(t, ownedTool(t, tools, "shell"), map[string]any{
		"description": "Run test command", "command": `for ((i=0;i<12000;i++)); do printf '0123456789\n'; done; printf 'TAIL-END'`, "run_in_background": true,
	})
	id := started.Data.(map[string]any)["backgroundTaskId"].(string)
	raw, _ := json.Marshal(map[string]any{"task_id": id, "block": true, "timeout": 30})
	result, err := ownedTool(t, tools, "task_output").Execute(t.Context(), directory, raw)
	if err != nil || result.OutputFile != path {
		t.Fatalf("background output did not retain its durable file: %v %+v", err, result)
	}
	full, err := os.ReadFile(path)
	if err != nil || string(full) != strings.Repeat("0123456789\n", 12000)+"TAIL-END" {
		t.Fatalf("background stream lost output: %v bytes=%d", err, len(full))
	}
}

func TestBackgroundOwnerAdmitsNewWorkAfterCompletedHistoryFills(t *testing.T) {
	tools, cleanup, _ := RunToolSetWithTasks(t.Context(), RunToolOptions{Shell: "bash"})
	defer cleanup()
	bash, output := ownedTool(t, tools, "shell"), ownedTool(t, tools, "task_output")
	running := executeOwned(t, bash, map[string]any{"description": "Run test command", "command": "sleep 120", "run_in_background": true})
	runningID := running.Data.(map[string]any)["backgroundTaskId"].(string)
	first, last := "", ""
	for i := 0; i < maxCompletedBackgroundTasks+3; i++ {
		out := executeOwned(t, bash, map[string]any{"description": "Run test command", "command": "printf done", "run_in_background": true})
		last = out.Data.(map[string]any)["backgroundTaskId"].(string)
		if first == "" {
			first = last
		}
		result := executeOwned(t, output, map[string]any{"task_id": last, "timeout": 10})
		if result.Data.(map[string]any)["task"].(map[string]any)["status"] != "completed" {
			t.Fatalf("task did not complete: %s", result.Text)
		}
	}
	latest := executeOwned(t, output, map[string]any{"task_id": last, "block": false})
	if latest.Data.(map[string]any)["task"].(map[string]any)["output"] != "done" {
		t.Fatalf("latest completed result was lost: %s", latest.Text)
	}
	active := executeOwned(t, output, map[string]any{"task_id": runningID, "block": false})
	if active.Data.(map[string]any)["task"].(map[string]any)["status"] != "running" {
		t.Fatalf("history eviction removed active work: %s", active.Text)
	}
	raw, _ := json.Marshal(map[string]any{"task_id": first, "block": false})
	if _, err := output.Execute(context.Background(), "", raw); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("old result did not expire explicitly: %v", err)
	}
	owner := bash.(shellTool).owner
	owner.mu.Lock()
	defer owner.mu.Unlock()
	if len(owner.tasks) != maxCompletedBackgroundTasks+1 || owner.active != 1 {
		t.Fatalf("unbounded task retention: total=%d active=%d", len(owner.tasks), owner.active)
	}
}

func TestBackgroundTasksAreScopedAndCleanupStopsOnlyOwnedProcess(t *testing.T) {
	tools, cleanup, _ := RunToolSetWithTasks(t.Context(), RunToolOptions{Shell: "bash"})
	defer cleanup()
	other, otherCleanup, _ := RunToolSetWithTasks(t.Context(), RunToolOptions{Shell: "bash"})
	defer otherCleanup()
	started := executeOwned(t, ownedTool(t, tools, "shell"), map[string]any{"description": "Run test command", "command": "printf started; sleep 30", "run_in_background": true})
	id := started.Data.(map[string]any)["backgroundTaskId"].(string)
	raw, _ := json.Marshal(map[string]any{"task_id": id})
	if _, err := ownedTool(t, other, "task_stop").Execute(context.Background(), "", raw); err == nil {
		t.Fatal("another run could stop this task")
	}
	begin := time.Now()
	cleanup()
	cleanup()
	if time.Since(begin) > 5*time.Second {
		t.Fatal("cleanup failed to join owned process")
	}
	result := executeOwned(t, ownedTool(t, tools, "task_output"), map[string]any{"task_id": id, "block": false})
	if result.Data.(map[string]any)["task"].(map[string]any)["status"] != "killed" {
		t.Fatalf("cleanup task status: %s", result.Text)
	}
	raw, _ = json.Marshal(map[string]any{"description": "Run test command", "command": "printf invalid", "run_in_background": true})
	if _, err := ownedTool(t, tools, "shell").Execute(context.Background(), "", raw); err == nil {
		t.Fatal("closed owner accepted task")
	}
}

func TestBackgroundTaskStopAndNonblockingOutput(t *testing.T) {
	tools, cleanup, _ := RunToolSetWithTasks(t.Context(), RunToolOptions{Shell: "bash"})
	defer cleanup()
	started := executeOwned(t, ownedTool(t, tools, "shell"), map[string]any{"description": "Run test command", "command": "sleep 30", "run_in_background": true})
	id := started.Data.(map[string]any)["backgroundTaskId"].(string)
	out := executeOwned(t, ownedTool(t, tools, "task_output"), map[string]any{"task_id": id, "block": false})
	if out.Data.(map[string]any)["retrieval_status"] != "not_ready" {
		t.Fatalf("nonblocking output: %s", out.Text)
	}
	waited := executeOwned(t, ownedTool(t, tools, "task_output"), map[string]any{"task_id": id, "block": true, "timeout": 1})
	if waited.Data.(map[string]any)["retrieval_status"] != "timeout" {
		t.Fatalf("bounded wait: %s", waited.Text)
	}
	executeOwned(t, ownedTool(t, tools, "task_stop"), map[string]any{"task_id": id})
	out = executeOwned(t, ownedTool(t, tools, "task_output"), map[string]any{"task_id": id})
	if out.Data.(map[string]any)["task"].(map[string]any)["status"] != "killed" {
		t.Fatalf("stop did not finish: %s", out.Text)
	}
}

func TestBackgroundTaskOwnerCancellationDoesNotAffectAnotherOwner(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tools, cleanup, _ := RunToolSetWithTasks(ctx, RunToolOptions{Shell: "bash"})
	defer cleanup()
	other, otherCleanup, _ := RunToolSetWithTasks(t.Context(), RunToolOptions{Shell: "bash"})
	defer otherCleanup()
	first := executeOwned(t, ownedTool(t, tools, "shell"), map[string]any{"description": "Run test command", "command": "sleep 30", "run_in_background": true})
	second := executeOwned(t, ownedTool(t, other, "shell"), map[string]any{"description": "Run test command", "command": "sleep 0.2; printf alive", "run_in_background": true})
	cancel()
	id := first.Data.(map[string]any)["backgroundTaskId"].(string)
	out := executeOwned(t, ownedTool(t, tools, "task_output"), map[string]any{"task_id": id, "timeout": 10})
	if out.Data.(map[string]any)["task"].(map[string]any)["status"] != "killed" {
		t.Fatalf("owner cancellation: %s", out.Text)
	}
	id = second.Data.(map[string]any)["backgroundTaskId"].(string)
	out = executeOwned(t, ownedTool(t, other, "task_output"), map[string]any{"task_id": id, "timeout": 10})
	if out.Data.(map[string]any)["task"].(map[string]any)["status"] != "completed" {
		t.Fatalf("other owner stopped: %s", out.Text)
	}
}

func TestRunShellKeepsEnvironmentLocalAndUsesExplicitShell(t *testing.T) {
	root := t.TempDir()
	before := os.Getenv("GCODE_TEST_CHILD_ONLY")
	out, err := RunShell(context.Background(), root, "bash", `printf '%s' "$GCODE_TEST_CHILD_ONLY"`, map[string]string{"GCODE_TEST_CHILD_ONLY": "child value"}, 10*time.Second, nil)
	if err != nil || out.Text != "child value" || os.Getenv("GCODE_TEST_CHILD_ONLY") != before {
		t.Fatalf("child env: %q %v", out.Text, err)
	}
	out, err = RunShell(context.Background(), root, "powershell", `[Console]::Write($env:GCODE_TEST_CHILD_ONLY)`, map[string]string{"GCODE_TEST_CHILD_ONLY": "powershell value"}, 60*time.Second, nil)
	_, pwshErr := exec.LookPath("pwsh")
	_, powershellErr := exec.LookPath("powershell")
	if pwshErr != nil && powershellErr != nil {
		if err == nil || !strings.Contains(err.Error(), "PowerShell shell requires") {
			t.Fatalf("missing PowerShell dependency: %v", err)
		}
	} else if err != nil || out.Text != "powershell value" {
		t.Fatalf("explicit PowerShell: %q %v", out.Text, err)
	}
	if _, err := RunShell(context.Background(), root, "invalid", "echo invalid", nil, time.Second, nil); err == nil {
		t.Fatal("accepted unknown shell")
	}
}

func TestRunToolsSourceOnlyManagedSessionEnvFile(t *testing.T) {
	root := t.TempDir()
	envFile := filepath.Join(root, "session env.sh")
	if err := os.WriteFile(envFile, []byte("export GCODE_TEST_SESSION_VALUE='session value'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tools, cleanup, _ := RunToolSetWithTasks(t.Context(), RunToolOptions{Shell: "bash", EnvFile: envFile, Env: map[string]string{"GCODE_TEST_ARGUMENT": "argument"}})
	defer cleanup()
	out := executeOwned(t, ownedTool(t, tools, "shell"), map[string]any{"description": "Run test command", "command": `printf '%s|%s' "$GCODE_TEST_SESSION_VALUE" "$GCODE_TEST_ARGUMENT"`})
	if out.Text != "session value|argument" {
		t.Fatalf("session environment: %s", out.Text)
	}
	if _, err := RunShell(context.Background(), root, "powershell", "echo x", map[string]string{"GCODE_SESSION_ENV_FILE": envFile}, time.Second, nil); err == nil {
		t.Fatal("PowerShell accepted Bash environment file")
	}
}
