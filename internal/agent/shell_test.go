package agent

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	tools, tasks := NewToolSet(t.Context(), RunToolOptions{Shell: resolveShell(shell), Env: env, OpenOutput: output})
	defer tasks.Close()
	args, err := json.Marshal(map[string]any{"command": command, "timeout": timeout.Seconds()})
	if err != nil {
		t.Fatal(err)
	}
	return ownedTool(t, tools, "shell").Execute(ctx, cwd, args)
}

func TestShellGuidanceByRuntime(t *testing.T) {
	for _, shell := range []string{"bash", "pwsh", "powershell"} {
		tool := shellTool{owner: &BackgroundTasks{shell: ShellRuntime{Name: shell}}}
		fields := tool.Definition().Parameters["properties"].(map[string]any)
		prompt := fields["command"].(map[string]any)["description"].(string)
		if strings.Contains(prompt, "Host:") || strings.Contains(prompt, "Shell:") || strings.Contains(prompt, "%s") {
			t.Fatalf("unexpected environment data in shell guidance: %q", prompt)
		}
		if strings.Contains(prompt, "rg --files") != (shell == "bash") || strings.Contains(prompt, "$env:NAME") != (shell != "bash") {
			t.Fatal(prompt)
		}
	}
}
