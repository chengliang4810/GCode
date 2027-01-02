package storage

import (
	"os/exec"
	"testing"
)

func TestPrepareRuntimeRejectsDirectoryJunction(t *testing.T) {
	store := runtimeTestStore(t)
	cmd := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", "sessions", "uploads")
	cmd.Dir = store.Directory()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create junction: %v: %s", err, out)
	}
	if err := PrepareRuntime(store); err == nil {
		t.Fatal("accepted a junction as a data directory")
	}
}
