package workspace

import (
	"fmt"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChangeCaptureStaysInsideItsScanLimits(t *testing.T) {
	dir := t.TempDir()
	// A file beyond the depth limit and a file beyond the size limit stay
	// unreported instead of stalling or crashing the engine.
	deep := filepath.Join(dir, strings.Repeat("level/", changeScanDepth+1))
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	deepFile := filepath.Join(deep, "deep.txt")
	large := filepath.Join(dir, "large.bin")
	if err := os.WriteFile(large, make([]byte, changeScanFile+1), 0o600); err != nil {
		t.Fatal(err)
	}
	session := contracts.Session{ID: "s", CWD: dir}
	before := BeforeShell(dir)

	if err := os.WriteFile(deepFile, []byte("deep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(large, []byte("small now\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	changes := before.Changes(session, model.Call{Name: "shell", ID: "call-limits"})
	for _, change := range changes {
		if change.Path == filepath.ToSlash(filepath.Join(strings.Repeat("level/", changeScanDepth+1), "deep.txt")) {
			t.Fatalf("the depth limit did not hold: %+v", change)
		}
	}
	if len(changes) != 1 {
		t.Fatalf("limit case reported %d changes: %+v", len(changes), changes)
	}
	// The large file is still a known write, but its bytes stayed over the
	// tracking limits, so the change carries the status without a content diff.
	change := changes[0]
	if change.Path != "large.bin" || change.Status != "modified" || change.Hunks != nil ||
		change.OldContent != "" || change.NewContent != "" || change.Additions != 0 || change.Deletions != 0 {
		t.Fatalf("oversized file claimed a content diff: %+v", change)
	}
}

func TestChangeCaptureDoesNotGuessBeyondATruncatedBaseline(t *testing.T) {
	dir := t.TempDir()
	for i := range changeScanFiles + 8 {
		name := filepath.Join(dir, fmt.Sprintf("file-%03d.txt", i))
		if err := os.WriteFile(name, []byte("stale\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tree := captureTree(dir)
	if !tree.cutOff || len(tree.files) != changeScanFiles {
		t.Fatalf("the file limit did not cap the snapshot: %d files, cut off %v", len(tree.files), tree.cutOff)
	}
	session := contracts.Session{ID: "s", CWD: dir}
	before := BeforeShell(dir)
	// Nothing is written, so a truncated baseline must not turn the files it
	// never recorded into reported changes.
	changes := before.Changes(session, model.Call{Name: "shell", ID: "call-idle"})
	if len(changes) != 0 {
		t.Fatalf("a truncated baseline invented %d changes: %+v", len(changes), changes)
	}
}
