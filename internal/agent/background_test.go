package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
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
func executeOwned(t *testing.T, tool Tool, args map[string]any) model.ToolOutput {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	out, err := tool.Execute(t.Context(), t.TempDir(), raw)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func testTools(t *testing.T) []Tool {
	t.Helper()
	tools, tasks := NewToolSet(t.Context(), RunToolOptions{})
	t.Cleanup(tasks.Close)
	return tools
}

func TestShellBackgroundSchema(t *testing.T) {
	schema := ownedTool(t, testTools(t), "shell").Definition().Parameters
	properties := schema["properties"].(map[string]any)
	if _, ok := properties["run_in_background"]; !ok {
		t.Errorf("missing background option: %v", schema)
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
	first, owner := NewToolSet(t.Context(), RunToolOptions{Shell: resolveShell("bash"), Env: environment, EnvFile: firstFile})
	defer owner.Close()
	environment["GCODE_TEST_SESSION"] = "mutated"
	original := ownedTool(t, first, "shell")
	raw, _ := json.Marshal(map[string]any{"command": `while [[ ! -f complete ]]; do sleep 0.02; done; printf '%s:%s' "$GCODE_TEST_SESSION" "$GCODE_TEST_TURN"`, "run_in_background": true})
	started, err := original.Execute(t.Context(), root, raw)
	if err != nil {
		t.Fatal(err)
	}
	id := started.Data.(map[string]any)["backgroundTaskId"].(string)
	second := owner.Tools(secondFile)
	for _, tc := range []struct {
		tools []Tool
		want  string
	}{{first, "old"}, {second, "new"}, {owner.Tools(""), ""}} {
		out := executeOwned(t, ownedTool(t, tc.tools, "shell"), map[string]any{"command": `printf '%s:%s' "$GCODE_TEST_SESSION" "$GCODE_TEST_TURN"`})
		if out.Text != "session:"+tc.want {
			t.Fatalf("turn expected %q, got %q", tc.want, out.Text)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "complete"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	result := executeOwned(t, ownedTool(t, second, "bash_output"), map[string]any{"task_id": id, "timeout": 10})
	task := result.Data.(map[string]any)["task"].(map[string]any)
	if task["output"] != "session:old" || task["status"] != "completed" || len(owner.List()) != 1 {
		t.Fatalf("previous task: %s", result.Text)
	}
}

func TestShellRejectsLongForegroundSleep(t *testing.T) {
	for _, c := range []struct{ shell, command string }{
		{"bash", "sleep 25"},
		{"bash", " sleep 25.5 && echo ready"},
		{"bash", "sleep 25; echo ready"},
		{"bash", "sleep 25s | cat"},
		{"bash", "sleep 0.5m"},
		{"bash", "sleep 10 15s"},
	} {
		tools, taskSet := NewToolSet(t.Context(), RunToolOptions{Shell: resolveShell(c.shell)})
		raw, _ := json.Marshal(map[string]string{"command": c.command})
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		_, err := ownedTool(t, tools, "shell").Execute(ctx, t.TempDir(), raw)
		cancel()
		taskSet.Close()
		if err == nil || !strings.Contains(err.Error(), "run_in_background") {
			t.Fatalf("command %q: %v", c.command, err)
		}
	}
	for _, command := range []string{"sleep 24.999", "printf 'sleep 25'", "echo started; sleep 30", "sleep $SECONDS"} {
		if longForegroundSleep(command) {
			t.Fatalf("blocked %q", command)
		}
	}
}

func TestBackgroundCompletionPublishedOnce(t *testing.T) {
	completed := make(chan contracts.BackgroundTask, 4)
	tools, owner := NewToolSet(t.Context(), RunToolOptions{TaskCompleted: func(task contracts.BackgroundTask, _ model.ToolOutput) { completed <- task }})
	defer owner.Close()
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
	owner.Close()
	if len(completed) != 0 {
		t.Fatalf("duplicate notifications: %d", len(completed))
	}
}

func TestBackgroundCompletionPreservesOutputBeyondPreview(t *testing.T) {
	for _, size := range []int{2048, 2049, maxToolBytes + 200} {
		root := t.TempDir()
		input := strings.Repeat("a", size-4) + "tail"
		if err := os.WriteFile(filepath.Join(root, "source.txt"), []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		result := make(chan model.ToolOutput, 1)
		path := filepath.Join(root, "output.txt")
		tools, owner := NewToolSet(t.Context(), RunToolOptions{
			OpenOutput: func(context.Context) (io.WriteCloser, string, error) {
				file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				return file, path, err
			},
			TaskCompleted: func(task contracts.BackgroundTask, report model.ToolOutput) {
				if task.Status != "completed" {
					t.Errorf("command failed: %s", task.Error)
				}
				result <- report
			},
		})
		t.Cleanup(owner.Close)
		started, err := ownedTool(t, tools, "shell").Execute(t.Context(), root, json.RawMessage(`{"command":"cat source.txt","run_in_background":true}`))
		if err != nil {
			t.Fatal(err)
		}
		select {
		case report := <-result:
			id := started.Data.(map[string]any)["backgroundTaskId"].(string)
			task, last, err := owner.Inspect(id)
			if err != nil || last.IsZero() || last.After(task.FinishedAt) || len(report.Text) > 2048 {
				t.Fatalf("output activity or preview missing: task=%+v activity=%v err=%v", task, last, err)
			}
			if size <= 2048 {
				if report.Text != input || report.OutputFile != "" {
					t.Fatal("short output was truncated or stored unnecessarily")
				}
				continue
			}
			full, err := os.ReadFile(report.OutputFile)
			if err != nil || string(full) != input {
				t.Fatalf("expected full %d-byte output, got %d bytes, %v", size, len(full), err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("notification did not arrive")
		}
	}
}

func TestBackgroundTaskRunsAndCanBeRetrieved(t *testing.T) {
	tools, taskSet := NewToolSet(t.Context(), RunToolOptions{})
	defer taskSet.Close()
	out := executeOwned(t, ownedTool(t, tools, "shell"), map[string]any{"description": "Run test command", "command": "sleep 0.1; printf 'background result'; printf 'warning' >&2", "run_in_background": true})
	id := out.Data.(map[string]any)["backgroundTaskId"].(string)
	result := executeOwned(t, ownedTool(t, tools, "bash_output"), map[string]any{"task_id": id, "block": true, "timeout": 10})
	data := result.Data.(map[string]any)
	task := data["task"].(map[string]any)
	if data["retrieval_status"] != "success" || task["status"] != "completed" || task["exit_code"] != 0 || !strings.Contains(task["output"].(string), "background result") {
		t.Fatalf("bad task result: %s", result.Text)
	}
	output := ownedTool(t, tools, "bash_output")
	for range 64 {
		polled := executeOwned(t, output, map[string]any{"task_id": id, "timeout": 0})
		if polled.Data.(map[string]any)["retrieval_status"] != "success" {
			t.Fatalf("zero-wait poll of a completed task: %s", polled.Text)
		}
	}
}

func TestShellPromotionPreservesProcessAndOutput(t *testing.T) {
	root := t.TempDir()
	completed := make(chan contracts.BackgroundTask, 1)
	tools, tasks := NewToolSet(t.Context(), RunToolOptions{Shell: resolveShell("bash"), TaskCompleted: func(task contracts.BackgroundTask, _ model.ToolOutput) { completed <- task }})
	defer tasks.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	shell := ownedTool(t, tools, "shell").(shellTool)
	startedTask, err := shell.start(ctx, root, "printf 'before '; while [[ ! -f release ]]; do sleep 0.05; done; printf after", "Wait for a file", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	out, err := shell.awaitForeground(ctx, startedTask, true, 50*time.Millisecond)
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
	result := executeOwned(t, ownedTool(t, tools, "bash_output"), map[string]any{"task_id": id, "timeout": 10})
	task := result.Data.(map[string]any)["task"].(map[string]any)
	if task["status"] != "completed" || task["output"] != "before after" {
		t.Fatalf("unexpected task result: %s", result.Text)
	}
	tasks.Close()
	select {
	case event := <-completed:
		if event.ID != id || event.Status != "completed" || event.Title != "Wait for a file" {
			t.Fatalf("event=%+v", event)
		}
	default:
		t.Fatal("promoted command did not notify on completion")
	}
}

func TestShellExplicitTimeoutStopsWithoutPromotion(t *testing.T) {
	tools, owner := NewToolSet(t.Context(), RunToolOptions{Shell: resolveShell("bash")})
	defer owner.Close()
	_, err := ownedTool(t, tools, "shell").Execute(t.Context(), t.TempDir(), json.RawMessage(`{"command":"printf started; sleep 10","timeout":0.5}`))
	if !errors.Is(err, context.DeadlineExceeded) || len(owner.List()) != 0 {
		t.Fatalf("timeout: %v, tasks=%v", err, owner.List())
	}
}

func TestShellSilenceCancelsPromotedProcess(t *testing.T) {
	if autoBackgroundAfter != 60*time.Second || shellStallAfter != 90*time.Second {
		t.Fatal("shell timing no longer matches tool instructions")
	}
	tools, owner := NewToolSet(t.Context(), RunToolOptions{Shell: resolveShell("bash")})
	defer owner.Close()
	shell := ownedTool(t, tools, "shell").(shellTool)
	task, err := shell.start(t.Context(), t.TempDir(), "printf ready >&2; sleep 15", "", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = shell.awaitForeground(t.Context(), task, true, 10*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	stop := task.watchSilence(time.Second)
	defer stop()
	select {
	case <-task.done:
		if task.status != "killed" || !strings.Contains(task.detail().Error, "stalled") || task.output.String() != "ready" {
			t.Fatalf("stall result: %+v, output=%q", task.detail(), task.output.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("silent process still running")
	}
}

func TestCanceledForegroundCommandNeverPromotes(t *testing.T) {
	tools, tasks := NewToolSet(t.Context(), RunToolOptions{})
	defer tasks.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err := ownedTool(t, tools, "shell").Execute(ctx, t.TempDir(), json.RawMessage(`{"command":"printf started; sleep 30","timeout":10}`))
	if !errors.Is(err, context.DeadlineExceeded) || len(tasks.List()) != 0 {
		t.Fatalf("foreground cancellation: %v, tasks=%v", err, tasks.List())
	}
}

func TestBackgroundTaskPreservesCompleteOutputBeyondMemoryLimit(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "background-output.txt")
	if err := os.WriteFile(filepath.Join(directory, "input.txt"), []byte(strings.Repeat("0123456789\n", 12000)), 0600); err != nil {
		t.Fatal(err)
	}
	tools, taskSet := NewToolSet(t.Context(), RunToolOptions{
		OpenOutput: func(context.Context) (io.WriteCloser, string, error) {
			file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			return file, path, err
		},
	})
	defer taskSet.Close()
	started, err := ownedTool(t, tools, "shell").Execute(t.Context(), directory, json.RawMessage(`{"command":"cat input.txt && printf 'TAIL-END'","run_in_background":true}`))
	if err != nil {
		t.Fatal(err)
	}
	id := started.Data.(map[string]any)["backgroundTaskId"].(string)
	raw, _ := json.Marshal(map[string]any{"task_id": id, "block": true, "timeout": 30})
	result, err := ownedTool(t, tools, "bash_output").Execute(t.Context(), directory, raw)
	if err != nil || result.OutputFile != path {
		t.Fatalf("background output did not retain its durable file: %v %+v", err, result)
	}
	full, err := os.ReadFile(path)
	if err != nil || string(full) != strings.Repeat("0123456789\n", 12000)+"TAIL-END" {
		t.Fatalf("background stream lost output: %v bytes=%d", err, len(full))
	}
}

func TestBackgroundOwnerAdmitsNewWorkAfterCompletedHistoryFills(t *testing.T) {
	tools, taskSet := NewToolSet(t.Context(), RunToolOptions{})
	defer taskSet.Close()
	shell, output := ownedTool(t, tools, "shell"), ownedTool(t, tools, "bash_output")
	running := executeOwned(t, shell, map[string]any{"description": "Run test command", "command": "sleep 120", "run_in_background": true})
	runningID := running.Data.(map[string]any)["backgroundTaskId"].(string)
	first, last := "", ""
	for i := 0; i < maxCompletedBackgroundTasks+3; i++ {
		out := executeOwned(t, shell, map[string]any{"description": "Run test command", "command": "printf done", "run_in_background": true})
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
	owner := shell.(shellTool).owner
	owner.mu.Lock()
	defer owner.mu.Unlock()
	if len(owner.tasks) != maxCompletedBackgroundTasks+1 || owner.active != 1 {
		t.Fatalf("unbounded task retention: total=%d active=%d", len(owner.tasks), owner.active)
	}
}

func TestBackgroundTasksAreScopedAndCleanupStopsOnlyOwnedProcess(t *testing.T) {
	tools, taskSet := NewToolSet(t.Context(), RunToolOptions{})
	defer taskSet.Close()
	other, otherTasks := NewToolSet(t.Context(), RunToolOptions{})
	defer otherTasks.Close()
	started := executeOwned(t, ownedTool(t, tools, "shell"), map[string]any{"description": "Run test command", "command": "printf started; sleep 30", "run_in_background": true})
	id := started.Data.(map[string]any)["backgroundTaskId"].(string)
	raw, _ := json.Marshal(map[string]any{"task_id": id})
	if _, err := ownedTool(t, other, "kill_shell").Execute(context.Background(), "", raw); err == nil {
		t.Fatal("another run could stop this task")
	}
	begin := time.Now()
	taskSet.Close()
	taskSet.Close()
	if time.Since(begin) > 5*time.Second {
		t.Fatal("cleanup failed to join owned process")
	}
	result := executeOwned(t, ownedTool(t, tools, "bash_output"), map[string]any{"task_id": id, "block": false})
	if result.Data.(map[string]any)["task"].(map[string]any)["status"] != "killed" {
		t.Fatalf("cleanup task status: %s", result.Text)
	}
	raw, _ = json.Marshal(map[string]any{"description": "Run test command", "command": "printf invalid", "run_in_background": true})
	if _, err := ownedTool(t, tools, "shell").Execute(context.Background(), "", raw); err == nil {
		t.Fatal("closed owner accepted task")
	}
}

func TestBackgroundTaskStopAndNonblockingOutput(t *testing.T) {
	tools, taskSet := NewToolSet(t.Context(), RunToolOptions{})
	defer taskSet.Close()
	started := executeOwned(t, ownedTool(t, tools, "shell"), map[string]any{"description": "Run test command", "command": "sleep 30", "run_in_background": true})
	id := started.Data.(map[string]any)["backgroundTaskId"].(string)
	out := executeOwned(t, ownedTool(t, tools, "bash_output"), map[string]any{"task_id": id, "block": false})
	if out.Data.(map[string]any)["retrieval_status"] != "not_ready" {
		t.Fatalf("nonblocking output: %s", out.Text)
	}
	waited := executeOwned(t, ownedTool(t, tools, "bash_output"), map[string]any{"task_id": id, "block": true, "timeout": 1})
	if waited.Data.(map[string]any)["retrieval_status"] != "timeout" {
		t.Fatalf("bounded wait: %s", waited.Text)
	}
	executeOwned(t, ownedTool(t, tools, "kill_shell"), map[string]any{"task_id": id})
	out = executeOwned(t, ownedTool(t, tools, "bash_output"), map[string]any{"task_id": id})
	if out.Data.(map[string]any)["task"].(map[string]any)["status"] != "killed" {
		t.Fatalf("stop did not finish: %s", out.Text)
	}
}

func TestBackgroundTaskOwnerCancellationDoesNotAffectAnotherOwner(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tools, taskSet := NewToolSet(ctx, RunToolOptions{})
	defer taskSet.Close()
	other, otherTasks := NewToolSet(t.Context(), RunToolOptions{})
	defer otherTasks.Close()
	first := executeOwned(t, ownedTool(t, tools, "shell"), map[string]any{"description": "Run test command", "command": "sleep 30", "run_in_background": true})
	second := executeOwned(t, ownedTool(t, other, "shell"), map[string]any{"description": "Run test command", "command": "sleep 0.2; printf alive", "run_in_background": true})
	cancel()
	id := first.Data.(map[string]any)["backgroundTaskId"].(string)
	out := executeOwned(t, ownedTool(t, tools, "bash_output"), map[string]any{"task_id": id, "timeout": 10})
	if out.Data.(map[string]any)["task"].(map[string]any)["status"] != "killed" {
		t.Fatalf("owner cancellation: %s", out.Text)
	}
	id = second.Data.(map[string]any)["backgroundTaskId"].(string)
	out = executeOwned(t, ownedTool(t, other, "bash_output"), map[string]any{"task_id": id, "timeout": 10})
	if out.Data.(map[string]any)["task"].(map[string]any)["status"] != "completed" {
		t.Fatalf("other owner stopped: %s", out.Text)
	}
}

func TestRunShellKeepsEnvironmentLocalAndUsesExplicitShell(t *testing.T) {
	root := t.TempDir()
	before := os.Getenv("GCODE_TEST_CHILD_ONLY")
	out, err := executeShell(t, t.Context(), root, DetectShell().Name, `printf '%s' "$GCODE_TEST_CHILD_ONLY"`, map[string]string{"GCODE_TEST_CHILD_ONLY": "child value"}, 10*time.Second, nil)
	if err != nil || out.Text != "child value" || os.Getenv("GCODE_TEST_CHILD_ONLY") != before {
		t.Fatalf("child env: %q %v", out.Text, err)
	}
	if _, err := executeShell(t, t.Context(), root, "invalid", "echo invalid", nil, time.Second, nil); err == nil {
		t.Fatal("accepted unknown shell")
	}
}

func TestRunToolsSourceOnlyManagedSessionEnvFile(t *testing.T) {
	root := t.TempDir()
	envFile := filepath.Join(root, "session env.sh")
	if err := os.WriteFile(envFile, []byte("export GCODE_TEST_SESSION_VALUE='session value'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tools, taskSet := NewToolSet(t.Context(), RunToolOptions{Shell: resolveShell("bash"), EnvFile: envFile, Env: map[string]string{"GCODE_TEST_ARGUMENT": "argument"}})
	defer taskSet.Close()
	out := executeOwned(t, ownedTool(t, tools, "shell"), map[string]any{"description": "Run test command", "command": `printf '%s|%s' "$GCODE_TEST_SESSION_VALUE" "$GCODE_TEST_ARGUMENT"`})
	if out.Text != "session value|argument" {
		t.Fatalf("session environment: %s", out.Text)
	}
	if _, err := newShellCommand(t.Context(), root, resolveShell("pwsh"), "echo x", map[string]string{"GCODE_SESSION_ENV_FILE": envFile}); err == nil {
		t.Fatal("PowerShell accepted Bash environment file")
	}
}
