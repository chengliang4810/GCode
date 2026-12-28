package agent

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestRunShellSpillsCompleteStreamBeyondMemoryLimit(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "complete-output.txt")
	input := strings.Repeat("0123456789\n", 12000)
	if err := os.WriteFile(filepath.Join(directory, "input.txt"), []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	opened := 0
	output, err := executeShell(t, t.Context(), directory, "bash",
		`cat input.txt && printf 'TAIL-END'`,
		nil, 30*time.Second, func(context.Context) (io.WriteCloser, string, error) {
			opened++
			file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			return file, path, err
		})
	if err != nil || opened != 1 || output.OutputFile != path || len(output.Text) > 64100 {
		t.Fatalf("stream output was not safely bounded: %v opened=%d path=%s bytes=%d", err, opened, output.OutputFile, len(output.Text))
	}
	full, err := os.ReadFile(path)
	if err != nil || string(full) != input+"TAIL-END" {
		t.Fatalf("stream output was truncated or duplicated: %v bytes=%d", err, len(full))
	}
}

func executeShell(t *testing.T, ctx context.Context, cwd, shell, command string, env map[string]string, timeout time.Duration, output func(context.Context) (io.WriteCloser, string, error)) (model.ToolOutput, error) {
	t.Helper()
	tools, tasks := NewToolSet(t.Context(), RunToolOptions{Shell: shell, Env: env, OpenOutput: output})
	defer tasks.Close()
	args, err := json.Marshal(map[string]any{"command": command, "timeout": timeout.Seconds()})
	if err != nil {
		t.Fatal(err)
	}
	return ownedTool(t, tools, "shell").Execute(ctx, cwd, args)
}

func TestShellGuidanceByRuntime(t *testing.T) {
	for _, shell := range []string{"bash", "fastsh"} {
		prompt := EnvironmentInstructions(shell)
		for _, phrase := range []string{"rg -n 'pattern' .", "rg --files"} {
			if !strings.Contains(prompt, phrase) {
				t.Fatalf("missing %q in %s", phrase, prompt)
			}
		}
		for _, phrase := range []string{"never PowerShell", "quote paths with spaces", "&&, ||", "last command's status", "No loops", "Python or Node.js"} {
			if strings.Contains(prompt, phrase) != (shell == "fastsh") {
				t.Fatalf("wrong guidance for %s: %s", shell, prompt)
			}
		}
	}
	def := ownedTool(t, testTools(t), "shell").Definition()
	if !strings.Contains(def.Description, "run_in_background") || !strings.Contains(def.Description, "rg") {
		t.Fatal(def.Description)
	}
}

func TestFastshDiagnostics(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows fastsh")
	}
	root := t.TempDir()
	t.Setenv("PATH", "")
	for _, tc := range []struct{ cmd, want string }{
		{"Get-ChildItem", "Get-ChildItem: command not found. Use POSIX commands"},
		{"for i in a b; do echo $i; done", "fastsh does not support loops"},
		{"echo ${1}", "use named variables"},
	} {
		out, err := executeShell(t, t.Context(), root, contracts.DefaultShell(), tc.cmd, nil, 10*time.Second, nil)
		if err == nil || !strings.Contains(out.Text, tc.want) || strings.Contains(out.Text, "fall back") || strings.Contains(out.Text, "run_batch") {
			t.Fatalf("%s: %q, %v", tc.cmd, out.Text, err)
		}
		if out.Data.(map[string]any)["stderr"] != out.Text {
			t.Fatalf("stderr mismatch: %+v", out.Data)
		}
	}
	const literal = "PowerShell cmdlet — fall back to pwsh or run_batch"
	out, err := executeShell(t, t.Context(), root, contracts.DefaultShell(), "printf '%s' '"+literal+"'; printf 'normal warning' >&2", nil, 10*time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	data := out.Data.(map[string]any)
	if data["stdout"] != literal || data["stderr"] != "normal warning" {
		t.Fatalf("unrelated output changed: %+v", data)
	}
}

func TestFastshBackgroundDiagnostics(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows fastsh")
	}
	t.Setenv("PATH", "")
	reported := make(chan string, 1)
	tools, tasks := NewToolSet(t.Context(), RunToolOptions{TaskCompleted: func(_ contracts.BackgroundTask, report model.ToolOutput) { reported <- report.Text }})
	defer tasks.Close()
	started := executeOwned(t, ownedTool(t, tools, "shell"), map[string]any{"command": "Get-Content notes.txt", "run_in_background": true})
	id := started.Data.(map[string]any)["backgroundTaskId"]
	result := executeOwned(t, ownedTool(t, tools, "task_output"), map[string]any{"task_id": id, "timeout": 10})
	task := result.Data.(map[string]any)["task"].(map[string]any)
	select {
	case preview := <-reported:
		if task["status"] != "failed" || task["exit_code"] != 127 || task["output"] != preview || !strings.Contains(preview, "Get-Content: command not found") || strings.Contains(preview, "pwsh") {
			t.Fatalf("task: %+v, preview: %q", task, preview)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("missing task notification")
	}
}
