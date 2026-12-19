package engine

import (
	"errors"
	"gcode/internal/workspace"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestFileIOAllowsPriorSnapshotsAndSerializesMutations(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[fail], func(t *testing.T) {
			core := openStorageTestCore(t, t.TempDir())
			defer core.Close()
			dir := t.TempDir()
			if !fail {
				if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("after"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			core.mu.Lock()
			core.state.Projects = []contracts.Project{{ID: "project", Path: dir}}
			core.state.Files = []contracts.File{{ID: "file", ProjectID: "project", Content: "before", Path: "notes.txt", Name: "notes.txt"}}
			core.mu.Unlock()
			started, release := make(chan struct{}), make(chan struct{})
			defer func() {
				select {
				case <-release:
				default:
					close(release)
				}
			}()
			done := make(chan error, 1)
			go func() {
				core.mu.Lock()
				defer core.mu.Unlock()
				var result workspace.ChangeResult
				err := core.withStateUnlocked(true, func() error {
					close(started)
					<-release
					var err error
					result, err = core.Files.Change(contracts.ChangeFile{Action: contracts.FileOpen, ID: "file"}, core.state.Projects[0], core.state.Files[0], true)
					return err
				})
				if err == nil && result.Updated {
					core.state.Files[0] = result.File
				}
				done <- err
			}()
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("file I/O did not start")
			}
			snapshots := make(chan contracts.Snapshot, 1)
			go func() { state, _ := core.Snapshot(t.Context()); snapshots <- state }()
			select {
			case state := <-snapshots:
				if len(state.Files) != 1 || state.Files[0].Content != "before" {
					t.Fatalf("exposed pending file state: %+v", state.Files)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("snapshot blocked on file I/O")
			}
			if core.mu.TryLock() {
				core.mu.Unlock()
				t.Fatal("mutation entered in-flight file operation")
			}
			close(release)
			err := <-done
			if (fail && !errors.Is(err, os.ErrNotExist)) || (!fail && err != nil) {
				t.Fatalf("operation: %v", err)
			}
			core.mu.Lock()
			actual := core.state.Files[0].Content
			core.mu.Unlock()
			want := "after"
			if fail {
				want = "before"
			}
			if actual != want {
				t.Fatalf("file state = %q, want %q", actual, want)
			}
		})
	}
}
