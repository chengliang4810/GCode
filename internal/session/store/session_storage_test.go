package store

import (
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

func TestLoadRechecksSharedRoots(t *testing.T) {
	home := t.TempDir()
	roots, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	defer roots.Close()
	second := filepath.Join(home, "second")
	if err := roots.RequestDirectory(second); err != nil {
		t.Fatal(err)
	}
	firstID, secondID := roots.ActiveRootID(), roots.Roots()[1].ID
	state := contracts.Snapshot{Messages: make(map[string][]contracts.Message)}
	writer := New(roots, &state)
	for _, id := range []string{firstID, secondID, firstID, secondID} {
		if _, err := writer.Create(contracts.CreateSession{}, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Commit(); err != nil {
		t.Fatal(err)
	}

	var loaded contracts.Snapshot
	reader := New(roots, &loaded)
	check := func(wantError string) {
		t.Helper()
		if err := reader.Load(); err != nil {
			t.Fatal(err)
		}
		if len(loaded.Sessions) != len(state.Sessions) {
			t.Fatalf("loaded %d sessions, want %d", len(loaded.Sessions), len(state.Sessions))
		}
		for i, s := range loaded.Sessions {
			want := ""
			if state.Sessions[i].StorageRootID == secondID {
				want = wantError
			}
			if s.StorageError != want {
				t.Fatalf("session %s storage error = %q, want %q", s.ID, s.StorageError, want)
			}
		}
	}
	check("")
	marker := filepath.Join(second, ".gcode-root.json")
	if err := os.Rename(marker, marker+".offline"); err != nil {
		t.Fatal(err)
	}
	_, err = roots.Resolve(secondID)
	if err == nil {
		t.Fatal("root without identity marker was accepted")
	}
	check(err.Error())
	if err := os.Rename(marker+".offline", marker); err != nil {
		t.Fatal(err)
	}
	check("")
}
