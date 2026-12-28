package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestBashUsesOwnedTemporaryDirectory(t *testing.T) {
	if _, err := bashExecutable(); err != nil {
		t.Skip(err)
	}
	temporary := filepath.ToSlash(t.TempDir())
	before := os.Getenv("TEMP")
	tools, taskSet := NewToolSet(context.Background(), RunToolOptions{Shell: resolveShell("bash"), Env: map[string]string{
		"TEMP": temporary, "TMP": temporary, "TMPDIR": temporary,
	}})
	defer taskSet.Close()
	raw := json.RawMessage(`{"description":"Run test command","command":"test \"$TEMP\" = \"$TMP\" && test \"$TMP\" = \"$TMPDIR\" && mktemp \"$TMPDIR/owned.XXXXXXXX\""}`)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := ownedTool(t, tools, "shell").Execute(ctx, temporary, raw)
	if err != nil {
		t.Fatalf("owned Bash failed: %s %v", out.Text, err)
	}
	path := strings.TrimSpace(out.Data.(map[string]any)["stdout"].(string))
	// Git Bash may print /c/...; let the same shell verify the created file's owner.
	raw, _ = json.Marshal(map[string]string{"description": "Run test command", "command": "test -f '" + strings.ReplaceAll(path, "'", "'\\''") + "' && case '" + strings.ReplaceAll(path, "'", "'\\''") + "' in \"$TMPDIR\"/*) printf OWNED;; *) exit 9;; esac"})
	out, err = ownedTool(t, tools, "shell").Execute(ctx, temporary, raw)
	if err != nil || !strings.Contains(out.Text, "OWNED") {
		t.Fatalf("mktemp escaped owned directory: %q %s %v", path, out.Text, err)
	}
	if os.Getenv("TEMP") != before {
		t.Fatal("child environment changed host TEMP")
	}
}

func TestBashAndHooksDoNotInheritProviderCredentials(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "ambient-provider-secret")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "ambient-cloud-secret")
	out, err := executeShell(t, t.Context(), t.TempDir(), "bash",
		`printf '%s|%s' "$ANTHROPIC_API_KEY" "$AWS_SECRET_ACCESS_KEY"`, nil, 10*time.Second, nil)
	if err != nil || out.Text != "|" {
		t.Fatalf("shell inherited credentials: %q %v", out.Text, err)
	}
	env := strings.Join(hookEnvironment(contracts.HookRule{}, HookInput{}), "\n")
	if strings.Contains(env, "ambient-provider-secret") || strings.Contains(env, "ambient-cloud-secret") {
		t.Fatal("hook inherited credentials")
	}
}

func TestHookProcessReceivesTypedEnvironmentWithoutJSONLeak(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	temporary := filepath.ToSlash(t.TempDir())
	input := HookInput{Event: contracts.HookSessionStart, CWD: t.TempDir(), Environment: map[string]string{
		"TEMP": temporary, "TMP": temporary, "TMPDIR": temporary, "GCODE_TEMP_HOOK_HELPER": "1",
	}}
	data, err := json.Marshal(input)
	if err != nil || strings.Contains(string(data), temporary) || strings.Contains(string(data), "GCODE_TEMP_HOOK_HELPER") {
		t.Fatalf("host process environment leaked into hook JSON: %s %v", data, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result, err := executeHookCommand(ctx, contracts.HookRule{Command: executable, Args: []string{"-test.run=^TestTempHookHelper$"}}, input)
	want := temporary + "\n" + temporary + "\n" + temporary
	if err != nil || result.ExitCode != 0 || result.Output != want {
		t.Fatalf("hook child did not receive defaults: %q %v", result.Output, err)
	}
}

func TestTempHookHelper(t *testing.T) {
	if os.Getenv("GCODE_TEMP_HOOK_HELPER") != "1" {
		return
	}
	_, _ = os.Stdout.WriteString(os.Getenv("TEMP") + "\n" + os.Getenv("TMP") + "\n" + os.Getenv("TMPDIR"))
	os.Exit(0)
}
