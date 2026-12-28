package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWindowsAgentShellOrder(t *testing.T) {
	bash, pwsh, legacy := resolveShell("bash"), resolveShell("pwsh"), resolveShell("powershell")
	broken := ShellRuntime{Name: "bash", path: filepath.Join(t.TempDir(), "missing.exe")}
	if bash.path != "" && chooseWindowsShell(bash, pwsh, legacy) != bash {
		t.Fatal("Git Bash did not take priority")
	}
	if pwsh.path != "" && chooseWindowsShell(broken, pwsh, legacy) != pwsh {
		t.Fatal("pwsh did not take priority")
	}
	if legacy.path == "" || chooseWindowsShell(broken, ShellRuntime{Name: "pwsh", path: legacy.path}, legacy) != legacy {
		t.Fatal("Windows PowerShell fallback or version probe failed")
	}
	if chooseWindowsShell(broken).Name != "unavailable" {
		t.Fatal("broken executable accepted")
	}
}

func TestWindowsPowerShellCommands(t *testing.T) {
	for _, name := range []string{"pwsh", "powershell"} {
		t.Run(name, func(t *testing.T) {
			sh := resolveShell(name)
			if sh.path == "" {
				t.Skip("shell not installed")
			}
			root := filepath.Join(t.TempDir(), "带 空格")
			if err := os.Mkdir(root, 0700); err != nil {
				t.Fatal(err)
			}
			tools, owner := NewToolSet(t.Context(), RunToolOptions{Shell: sh, EnvFile: filepath.Join(root, "hook.sh")})
			defer owner.Close()
			shell := ownedTool(t, tools, "shell")
			run := func(script string, wantExit int) {
				t.Helper()
				raw, _ := json.Marshal(map[string]any{"command": script})
				out, err := shell.Execute(t.Context(), root, raw)
				if wantExit == 0 {
					if err != nil || !strings.Contains(out.Text, "中文成功") || !strings.Contains(out.Text, "ripgrep 15.2.0") {
						t.Fatalf("output=%q err=%v", out.Text, err)
					}
				} else if err == nil || !strings.Contains(err.Error(), "exit status 7") {
					t.Fatalf("exit status lost: %q %v", out.Text, err)
				}
			}
			run("if ($env:GCODE_SESSION_ENV_FILE) { throw 'Bash environment leaked' }\nWrite-Output '中文成功'\nrg --version", 0)
			run("cmd.exe /d /c exit 7", 7)
			ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
			defer cancel()
			_, err := shell.Execute(ctx, root, json.RawMessage(`{"command":"Start-Sleep -Seconds 30"}`))
			if err == nil || ctx.Err() == nil {
				t.Fatalf("cancel: %v", err)
			}
		})
	}
}

func TestWindowsBashSnapshotLifecycle(t *testing.T) {
	sh := resolveShell("bash")
	if sh.path == "" {
		t.Skip("Git Bash not installed")
	}
	home := filepath.Join(t.TempDir(), "profile 中文")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	profile := filepath.Join(home, ".bashrc")
	writeProfile := func(value string) {
		t.Helper()
		text := "printf x >> \"$HOME/loads\"\nexport PATH=\"/snapshot-tools:$HOME/bin:$PATH\"\nhello() { printf '" + value + "'; }\nalias welcome='hello'\nalias rg='false'\nalias ttywrap='winpty fake'\nshopt -s nullglob\n"
		if err := os.WriteFile(profile, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(home, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "bin", "rg"), []byte("#!/bin/bash\nexit 5\n"), 0700); err != nil {
		t.Fatal(err)
	}
	writeProfile("first")
	tools, owner := NewToolSet(t.Context(), RunToolOptions{Shell: sh})
	defer owner.Close()
	shell := ownedTool(t, tools, "shell")
	check := func(want string) {
		t.Helper()
		raw, _ := json.Marshal(map[string]string{"command": `shopt -q nullglob && [[ "$PATH" == *"/snapshot-tools:"* ]] || exit 2
alias ttywrap >/dev/null 2>&1 && exit 3
rg --version >/dev/null || exit 4
welcome`})
		out, err := shell.Execute(t.Context(), home, raw)
		if err != nil || out.Text != want {
			t.Fatalf("snapshot got %q (%v), want %q", out.Text, err, want)
		}
	}
	check("first")
	if _, err := os.Stat(filepath.Join(home, ".bash_profile")); !os.IsNotExist(err) {
		t.Fatal("startup created a login profile")
	}
	path := owner.snapshot.file
	writeProfile("second")
	check("first")
	if owner.snapshot.file != path {
		t.Fatal("snapshot not reused")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	check("second")
	if data, err := os.ReadFile(filepath.Join(home, "loads")); err != nil || string(data) != "xx" {
		t.Fatalf("profile loads %q: %v", data, err)
	}
	path = owner.snapshot.file
	owner.Close()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("snapshot survived close")
	}
}
