package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gcode/internal/model"
	"gcode/internal/processutil"
	"gcode/internal/ripgrep"
)

var ErrShellUnavailable = errors.New("shell unavailable")

func DefaultShell() string {
	if runtime.GOOS == "windows" {
		return "powershell"
	}
	return "bash"
}

func EnvironmentInstructions(cwd, shell string) string {
	if shell == "" {
		shell = DefaultShell()
	}
	return fmt.Sprintf("Host: %s. Working directory: %q. Shell: %s (fresh process, no profile). Use rg for search and rg --files to list files.", runtime.GOOS, cwd, shell)
}

// RunShell runs command in the requested shell without loading user profiles.
// Environment overrides belong only to this child process.
func RunShell(ctx context.Context, cwd, shell, command string, env map[string]string, timeout time.Duration, openOutput func() (io.WriteCloser, string, error)) (model.ToolOutput, error) {
	if timeout <= 0 {
		return model.ToolOutput{}, errors.New("shell timeout must be positive")
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd, err := newShellCommand(runCtx, cwd, shell, command, env)
	if err != nil {
		return model.ToolOutput{}, err
	}
	var output, stdout, stderr boundedOutput
	output.openOutput = openOutput
	cmd.Stdout, cmd.Stderr = io.MultiWriter(&output, &stdout), io.MultiWriter(&output, &stderr)
	err = cmd.Run()
	if err != nil && cmd.Process == nil && runCtx.Err() == nil {
		err = fmt.Errorf("%w: %w", ErrShellUnavailable, err)
	}
	err = errors.Join(err, output.Close())
	if runCtx.Err() != nil {
		err = errors.Join(err, runCtx.Err())
	}
	return model.ToolOutput{Text: output.String(), OutputFile: output.OutputPath(), Data: map[string]any{"stdout": stdout.String(), "stderr": stderr.String(), "interrupted": runCtx.Err() != nil}}, err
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
	case "powershell":
		if env["GCODE_SESSION_ENV_FILE"] != "" {
			return nil, errors.New("session Bash environment files are not supported by PowerShell")
		}
		program = "pwsh"
		if _, err := exec.LookPath(program); err != nil {
			program = "powershell"
			if _, err := exec.LookPath(program); err != nil {
				return nil, fmt.Errorf("%w: PowerShell shell requires pwsh or powershell on PATH", ErrShellUnavailable)
			}
		}
		argv = []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", "$ErrorActionPreference='Stop'; $OutputEncoding=[Console]::OutputEncoding=[System.Text.UTF8Encoding]::new($false); $LASTEXITCODE=0;\n" + command + "\nif ($LASTEXITCODE) { exit $LASTEXITCODE }"}
	default:
		return nil, fmt.Errorf("unsupported shell %q; expected bash or powershell", shell)
	}
	cmd := exec.CommandContext(ctx, program, argv...)
	cmd.Dir = cwd
	rg, err := ripgrep.Path()
	if err != nil {
		return nil, fmt.Errorf("%w: prepare bundled rg: %w", ErrShellUnavailable, err)
	}
	variables := processutil.Environment(processutil.ToolEnvironment(os.Environ()), env)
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
			return "", errors.New("Bash requires bash on PATH")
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
	return "", errors.New("Bash requires Git Bash on Windows; install Git for Windows or set GCODE_GIT_BASH_PATH")
}
