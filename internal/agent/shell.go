package agent

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gcode/internal/processutil"
	"gcode/internal/ripgrep"
)

var ErrShellUnavailable = errors.New("shell unavailable")

//go:embed shell.md
var shellGuidance string

//go:embed powershell.md
var powershellGuidance string

type ShellRuntime struct {
	Name string
	path string
}

func DetectShell() ShellRuntime {
	if runtime.GOOS != "windows" {
		return resolveShell("bash")
	}
	return chooseWindowsShell(resolveShell("bash"), resolveShell("pwsh"), resolveShell("powershell"))
}

func resolveShell(name string) ShellRuntime {
	var path string
	switch name {
	case "bash":
		path, _ = bashExecutable()
	case "pwsh", "powershell":
		path, _ = exec.LookPath(name + ".exe")
		if !filepath.IsAbs(path) && runtime.GOOS == "windows" {
			base, sub := os.Getenv("ProgramFiles"), "PowerShell/7/pwsh.exe"
			if name == "powershell" {
				base, sub = os.Getenv("SystemRoot"), "System32/WindowsPowerShell/v1.0/powershell.exe"
			}
			if filepath.IsAbs(base) {
				path, _ = exec.LookPath(filepath.Join(base, sub))
			}
		}
	}
	return ShellRuntime{Name: name, path: path}
}

func chooseWindowsShell(candidates ...ShellRuntime) ShellRuntime {
	for _, sh := range candidates {
		if !filepath.IsAbs(sh.path) {
			continue
		}
		args := []string{"--noprofile", "--norc", "-c", "test -n \"$BASH_VERSION\""}
		if sh.Name != "bash" {
			check := "exit 0"
			if sh.Name == "pwsh" {
				check = "if ($PSVersionTable.PSVersion.Major -lt 7) {exit 1}"
			}
			args = []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", check}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		cmd := exec.CommandContext(ctx, sh.path, args...)
		cmd.Env = processutil.ToolEnvironment(os.Environ())
		processutil.CancelProcessTree(cmd)
		err := cmd.Run()
		cancel()
		if err == nil {
			return sh
		}
	}
	return ShellRuntime{Name: "unavailable"}
}

func EnvironmentInstructions(shell string) string {
	switch shell {
	case "pwsh", "powershell":
		if shell == "pwsh" {
			shell = "pwsh (PowerShell 7)"
		} else {
			shell = "powershell (Windows PowerShell)"
		}
		return fmt.Sprintf(strings.TrimSpace(powershellGuidance), runtime.GOOS, shell)
	case "unavailable":
		return "Shell unavailable. Use the dedicated file and search tools."
	}
	return fmt.Sprintf(strings.TrimSpace(shellGuidance), runtime.GOOS, shell)
}

func newShellCommand(ctx context.Context, cwd string, shell ShellRuntime, command string, env map[string]string) (*exec.Cmd, error) {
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
	if shell.path == "" {
		return nil, fmt.Errorf("%w: %s", ErrShellUnavailable, shell.Name)
	}
	var argv []string
	switch shell.Name {
	case "bash":
		if env["GCODE_SESSION_ENV_FILE"] != "" {
			command = "if [ -f \"$GCODE_SESSION_ENV_FILE\" ]; then source \"$GCODE_SESSION_ENV_FILE\" || exit $?; fi\n" + command
		}
		if path := env["GCODE_BASH_SNAPSHOT"]; path != "" {
			command = "source \"$GCODE_BASH_SNAPSHOT\" || exit $?\nexport PATH=\"$GCODE_RG_DIR:$PATH\"\nunset GCODE_RG_DIR GCODE_BASH_SNAPSHOT\n" + command
		}
		argv = []string{"--noprofile", "--norc", "-o", "pipefail", "-c", command}
	case "pwsh", "powershell":
		if env["GCODE_SESSION_ENV_FILE"] != "" {
			return nil, errors.New("PowerShell cannot source Bash environment files")
		}
		script := "$ErrorActionPreference='Stop'\n[Console]::OutputEncoding=$OutputEncoding=[Text.UTF8Encoding]::new($false)\n" + command + "\nif (-not $?) { if ($LASTEXITCODE) { exit $LASTEXITCODE }; exit 1 }"
		argv = []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script}
	default:
		return nil, ErrShellUnavailable
	}
	cmd := exec.CommandContext(ctx, shell.path, argv...)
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
		case strings.EqualFold(name, "GCODE_RG_DIR"), strings.EqualFold(name, "BASH_ENV"), strings.EqualFold(name, "ENV"):
			continue
		case name == "PATH" || runtime.GOOS == "windows" && strings.EqualFold(name, "PATH"):
			if value != "" {
				path += string(os.PathListSeparator) + value
			}
			continue
		case name == "GCODE_SESSION_ENV_FILE" || name == "GCODE_BASH_SNAPSHOT":
			entry = name + "=" + filepath.ToSlash(value)
		}
		cmd.Env = append(cmd.Env, entry)
	}
	if env["GCODE_BASH_SNAPSHOT"] != "" {
		// Git for Windows prepends its own tools before the inherited PATH.
		dir := filepath.ToSlash(filepath.Dir(rg))
		if len(dir) >= 3 && dir[1:3] == ":/" {
			dir = "/" + strings.ToLower(dir[:1]) + dir[2:]
		}
		cmd.Env = append(cmd.Env, "GCODE_RG_DIR="+dir)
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
		if info, err := os.Stat(configured); !filepath.IsAbs(configured) || err != nil || !info.Mode().IsRegular() {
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
	if path, err := exec.LookPath("bash.exe"); err == nil {
		// Only accept Git for Windows, never a WSL launcher.
		dir := filepath.Dir(path)
		for _, root := range []string{filepath.Dir(dir), filepath.Dir(filepath.Dir(dir))} {
			if _, err := os.Stat(filepath.Join(root, "cmd", "git.exe")); err == nil {
				candidates = append(candidates, filepath.Join(root, "bin", "bash.exe"))
			}
		}
	}
	for _, candidate := range candidates {
		if !filepath.IsAbs(candidate) {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate, nil
		}
	}
	return "", errors.New("install Git for Windows or set GCODE_GIT_BASH_PATH to use Git Bash")
}
