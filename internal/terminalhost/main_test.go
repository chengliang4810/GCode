package terminalhost

import (
	"bytes"
	"testing"
	"time"

	"gcode/internal/testenv"
)

func waitShellReady(t *testing.T, host *Session) {
	t.Helper()
	if err := testenv.InitializeShell(host.Write); err != nil {
		t.Fatal(err)
	}
	waitShellPrompt(t, host, 0)
}

func waitShellPrompt(t *testing.T, host *Session, offset int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if bytes.Contains(host.History()[offset:], []byte(testenv.ShellPrompt())) {
			return
		}
		select {
		case <-host.Done():
			t.Fatalf("shell exited before its prompt: %q", host.History())
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("shell did not become ready: %q", host.History())
}
