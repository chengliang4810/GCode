package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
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
	if change.Path != "large.bin" || change.Status != "modified" || !change.ContentUnavailable || change.Hunks != nil ||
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
	if err := os.WriteFile(filepath.Join(dir, "000-first.txt"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, change := range before.Changes(session, model.Call{Name: "shell", ID: "displace"}) {
		if change.Status == "deleted" {
			t.Fatalf("file pushed past the scan limit was reported deleted: %s", change.Path)
		}
	}
}

func TestShellRecreationDistinguishesEmptyAndUncapturedContent(t *testing.T) {
	limit := strings.Repeat("x", changeScanFile)
	for _, tc := range []struct {
		name, original, replacement string
	}{
		{"limit to empty", limit, ""},
		{"over limit to empty", limit + "x", ""},
		{"small to limit", "small", limit},
		{"small to over limit", "small", limit + "x"},
		{"empty to over limit", "", limit + "x"},
		{"empty to empty", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := contracts.Project{ID: "p", Path: t.TempDir()}
			session := contracts.Session{ID: "s", ProjectID: project.ID, CWD: project.Path}
			path := filepath.Join(project.Path, "file.txt")
			if err := os.WriteFile(path, []byte(tc.original), 0600); err != nil {
				t.Fatal(err)
			}
			var files Files
			opened, err := files.Change(contracts.ChangeFile{Action: contracts.FileOpen}, project, contracts.File{
				Name: "file.txt", Path: "file.txt", ProjectID: project.ID,
			}, true)
			if err != nil {
				t.Fatal(err)
			}
			state := contracts.Snapshot{Projects: []contracts.Project{project}, Files: []contracts.File{opened.File}}
			var reply ReplyChanges
			for _, status := range []string{"deleted", "added"} {
				before := BeforeShell(project.Path)
				if status == "deleted" {
					err = os.Remove(path)
				} else {
					err = os.WriteFile(path, []byte(tc.replacement), 0600)
				}
				if err != nil {
					t.Fatal(err)
				}
				changes := before.Changes(session, model.Call{Name: "shell", ID: status})
				if len(changes) != 1 || changes[0].Status != status {
					t.Fatalf("expected one %s change", status)
				}
				plans := PlanChanges(state.Changes, session.ID, changes)
				plans.Compute()
				plans.Apply(&state, session)
				reply.Record(changes)
			}
			want := tc.replacement
			if len(want) > changeScanFile {
				want = tc.original
				save := contracts.ChangeFile{Action: contracts.FileSave, Version: state.Files[0].Version, Text: "stale edit"}
				if _, err := files.Change(save, project, state.Files[0], true); !errors.Is(err, errFileSaveConflict) {
					t.Fatalf("stale save did not detect the replacement: %v", err)
				}
			}
			disk, err := os.ReadFile(path)
			if err != nil || string(disk) != tc.replacement {
				t.Fatalf("unexpected disk data (%d bytes): %v", len(disk), err)
			}
			if file := state.Files[0]; file.Content != want || file.Version != contracts.FileVersion([]byte(want)) {
				t.Errorf("open file has %d bytes, version %d, expected %d bytes with matching version", len(file.Content), file.Version, len(want))
			}
			summary := reply.Summary()
			if tc.original == tc.replacement {
				if len(state.Changes) != 0 || len(summary) != 0 {
					t.Fatal("restored empty file retained a net change")
				}
				return
			}
			if len(state.Changes) != 1 || state.Changes[0].Status != "modified" || len(summary) != 1 || summary[0].Status != "modified" {
				t.Fatalf("expected a modification in both projections, got %d session and %d reply changes", len(state.Changes), len(summary))
			}
			tracked := max(len(tc.original), len(tc.replacement)) <= changeScanFile
			if net := state.Changes[0]; net.ContentUnavailable == tracked || (len(net.Hunks) != 0) != tracked || summary[0].HasDiff != tracked ||
				tracked && (net.OldContent != tc.original || net.NewContent != tc.replacement || summary[0].Before != tc.original || summary[0].After != tc.replacement) {
				t.Fatalf("session and reply must agree on whether both contents were captured (expected %v)", tracked)
			}
		})
	}
}
