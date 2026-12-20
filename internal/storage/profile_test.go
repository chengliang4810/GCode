package storage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultProfileUsesHomeDirectly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	want := filepath.Join(home, ".gcode")
	dir, err := ConfigDirectoryFor(Options{})
	if err != nil || dir != want {
		t.Fatalf("configuration directory = %q, %v", dir, err)
	}
	if _, err := os.Stat(want); !os.IsNotExist(err) {
		t.Fatalf("read-only resolution created a directory: %v", err)
	}
	store := mustOpen(t, Options{})
	if store.ConfigDirectory() != want || store.Directory() != want {
		t.Fatalf("got %q and %q", store.ConfigDirectory(), store.Directory())
	}
	if err := store.Save("settings.json", map[string]int{"test": 42}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{locationFile, rootMarkerFile, "settings.json"} {
		if _, err := os.Stat(filepath.Join(want, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(want, "host")); !os.IsNotExist(err) {
		t.Fatalf("unexpected nested data directory: %v", err)
	}
	reopened := mustOpen(t, Options{Directory: want})
	var data map[string]int
	if err := reopened.Load("settings.json", &data); err != nil || data["test"] != 42 {
		t.Fatalf("reopen with explicit directory: %v, %v", data, err)
	}
}

func TestProjectConfigDirectoryDistinguishesGlobalFromSeparateProfiles(t *testing.T) {
	home := t.TempDir()
	local := filepath.Join(home, ".gcode")
	if err := os.Mkdir(local, 0700); err != nil {
		t.Fatal(err)
	}
	if got := ProjectConfigDirectory(t.TempDir(), home); got != local {
		t.Fatalf("lost separate project config: %q", got)
	}
	if got := ProjectConfigDirectory(local, home); got != "" {
		t.Fatalf("overlapping settings at %q", got)
	}
	alias := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(home, alias); err != nil {
		t.Logf("directory alias unavailable: %v", err)
		return
	}
	if got := ProjectConfigDirectory(local, alias); got != "" {
		t.Fatalf("overlapping settings via alias %q", got)
	}
}
