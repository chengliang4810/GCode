package fastsh

import (
	"bytes"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"gcode/internal/processutil"
)

func TestStderrKeepsSplitDiagnosticsAndOrdinaryText(t *testing.T) {
	path, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), path, "run", "--quiet", "--no-stdin", "--", "Get-ChildItem")
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"PATH=" + cmd.Dir, "FASTSH_NO_METRICS=1"}
	processutil.HideConsole(cmd)
	var exit *exec.ExitError
	if _, err := cmd.Output(); !errors.As(err, &exit) || exit.ExitCode() != 127 || !bytes.Contains(exit.Stderr, []byte("fall back to pwsh")) {
		t.Fatalf("unexpected fastsh error: %v", err)
	}
	prefix := strings.Repeat("中文 warning ", 4096)
	const suffix = "without final newline"
	for split := 0; split <= len(exit.Stderr); split++ {
		var result bytes.Buffer
		stderr := Stderr{Writer: &result}
		for _, chunk := range [][]byte{[]byte(prefix), exit.Stderr[:split], exit.Stderr[split:], []byte(suffix)} {
			if n, err := stderr.Write(chunk); err != nil || n != len(chunk) {
				t.Fatalf("write: %d, %v", n, err)
			}
		}
		if err := stderr.Flush(); err != nil {
			t.Fatal(err)
		}
		if result.String() != prefix+"Get-ChildItem: command not found. Use POSIX commands such as ls, rg or cat.\n"+suffix {
			t.Fatalf("changed output at split %d", split)
		}
	}
}
