package storage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProcessEnvironmentStaysAtOwningRoot(t *testing.T) {
	home := t.TempDir()
	first, err := Open(Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	oldID := first.ActiveRootID()
	oldDirectory := first.Directory()
	next := filepath.Join(t.TempDir(), "next")
	if err := first.RequestDirectory(next); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for rootID, directory := range map[string]string{oldID: oldDirectory, store.ActiveRootID(): next} {
		env, err := store.ProcessEnvironment(rootID, "session-owner")
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.ToSlash(filepath.Join(directory, "tmp", "processes", "session-owner"))
		if env["TEMP"] != want || env["TMP"] != want || env["TMPDIR"] != want {
			t.Fatalf("wrong root environment: %v want %s", env, want)
		}
		if err := os.RemoveAll(filepath.Join(directory, "tmp", "processes")); err != nil {
			t.Fatal(err)
		}
		if rebuilt, err := store.ProcessEnvironment(rootID, "session-owner"); err != nil || rebuilt["TMPDIR"] != want {
			t.Fatalf("process directory not rebuilt: %v, %v", rebuilt, err)
		}
		if info, err := os.Stat(filepath.FromSlash(want)); err != nil || !info.IsDir() {
			t.Fatal("process directory not created", err)
		}
	}
	if _, err := store.ProcessEnvironment(oldID, "../outside"); err == nil {
		t.Fatal("unsafe process owner accepted")
	}
	if _, err := store.ProcessEnvironment("unavailable-root", "owner"); err == nil {
		t.Fatal("unavailable owner silently fell back to active root")
	}
}
