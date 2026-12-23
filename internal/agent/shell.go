package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gcode/internal/fastsh"
	"gcode/internal/processutil"
	"gcode/internal/ripgrep"
)

var ErrShellUnavailable = errors.New("shell unavailable")

func EnvironmentInstructions(cwd, shell string) string {
	text := fmt.Sprintf("Host: %s. Working directory: %q. Shell: %s (fresh process, no profile).", runtime.GOOS, cwd, shell)
	text += " Search local code with `rg -n 'pattern' .` (add `-g '*.go'` to filter). Include a search path. List files with `rg --files`."
	if shell == "fastsh" {
		text += " Use only fastsh (POSIX subset), never PowerShell. Use / and quote paths with spaces." +
			" Chain commands with &&, || or `;`. Pipelines return the last command's status, so run checks directly." +
			" No loops, if, case or shell functions. For complex logic use Python or Node.js if available."
	}
	return text
}

func newShellCommand(ctx context.Context, cwd, shell, command string, env map[string]string) (*exec.Cmd, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(command) == "" {
		return nil, errors.New("shell command is required")
	}
	for key, value := range env {
		if key == "" || strings.ContainsAny(key, "=\x00") || strings.ContainsRune(value, '\x00') {
			return nil, errors.New("invalid shell environment variable")
		}
	}
	var fixedEnv map[string]string
	var program string
	var argv []string
	switch shell {
	case "bash":
		path, err := bashExecutable()
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrShellUnavailable, err)
		}
		program = path
		if env["GCODE_SESSION_ENV_FILE"] != "" {
			command = "if [ -f \"$GCODE_SESSION_ENV_FILE\" ]; then source \"$GCODE_SESSION_ENV_FILE\" || exit $?; fi\n" + command
		}
		argv = []string{"--noprofile", "--norc", "-o", "pipefail", "-c", command}
	case "fastsh":
		if env["GCODE_SESSION_ENV_FILE"] != "" {
			return nil, errors.New("fastsh does not source Bash environment files")
		}
		path, err := fastsh.Path()
		if err != nil {
			return nil, fmt.Errorf("%w: prepare bundled fastsh: %w", ErrShellUnavailable, err)
		}
		program = path
		fixedEnv = map[string]string{"FASTSH_NO_METRICS": "1", "FASTSH_NO_BUILTIN": "rg"}
		argv = []string{"run", "--quiet", "--no-stdin", "--", command}
	default:
		return nil, fmt.Errorf("unsupported shell %q; expected bash or fastsh", shell)
	}
	cmd := exec.CommandContext(ctx, program, argv...)
	cmd.Dir = cwd
	rg, err := ripgrep.Path()
	if err != nil {
		return nil, fmt.Errorf("%w: prepare bundled rg: %w", ErrShellUnavailable, err)
	}
	variables := processutil.Environment(processutil.ToolEnvironment(os.Environ()), env, fixedEnv)
	path := filepath.Dir(rg)
	for _, entry := range variables {
		name, value, _ := strings.Cut(entry, "=")
		switch {
		case strings.EqualFold(name, "BASH_ENV"), strings.EqualFold(name, "ENV"):
			continue
		case name == "PATH" || runtime.GOOS == "windows" && strings.EqualFold(name, "PATH"):
			if value != "" {
				path += string(os.PathListSeparator) + value
			}
			continue
		case name == "GCODE_SESSION_ENV_FILE":
			entry = name + "=" + filepath.ToSlash(value)
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, "PATH="+path)
	cmd.WaitDelay = 2 * time.Second
	processutil.CancelProcessTree(cmd)
	return cmd, nil
}

func bashExecutable() (string, error) {
	if runtime.GOOS != "windows" {
		path, err := exec.LookPath("bash")
		if err != nil {
			return "", errors.New("bash executable not found in PATH")
		}
		return path, nil
	}
	if configured := os.Getenv("GCODE_GIT_BASH_PATH"); configured != "" {
		if info, err := os.Stat(configured); err != nil || info.IsDir() {
			return "", fmt.Errorf("GCODE_GIT_BASH_PATH does not identify a Bash executable: %q", configured)
		}
		return configured, nil
	}
	candidates := []string{}
	if git, err := exec.LookPath("git"); err == nil {
		root := filepath.Dir(filepath.Dir(git))
		candidates = append(candidates, filepath.Join(root, "bin", "bash.exe"))
	}
	for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs")} {
		if root != "" {
			candidates = append(candidates, filepath.Join(root, "Git", "bin", "bash.exe"))
		}
	}
	if path, err := exec.LookPath("bash"); err == nil {
		// Windows' System32 bash.exe is a WSL launcher and has different path
		// semantics. Do not silently run a Git Bash script through WSL.
		windows := strings.ToLower(filepath.Clean(os.Getenv("WINDIR")))
		if !strings.HasPrefix(strings.ToLower(path), windows+string(filepath.Separator)) {
			candidates = append(candidates, path)
		}
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate, nil
		}
	}
	return "", errors.New("install Git for Windows or set GCODE_GIT_BASH_PATH to use Git Bash")
}
