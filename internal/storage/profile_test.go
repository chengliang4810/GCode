package storage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHostProfileLeavesPreviousDataUntouched(t *testing.T) {
	home := t.TempDir()
	previous := filepath.Join(home, ".gcode")
	if err := os.Mkdir(previous, 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"engine.json": `{"sessions":["preserve"]}`, locationFile: `{"version":2}`}
	for name, value := range files {
		if err := os.WriteFile(filepath.Join(previous, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	store := mustOpen(t, Options{Home: home})
	if store.ConfigDirectory() != filepath.Join(previous, "host") {
		t.Fatal(store.ConfigDirectory())
	}
	if err := store.Save("engine.json", map[string]int{"schema": 1}); err != nil {
		t.Fatal(err)
	}
	if other, err := Open(Options{Home: home, Directory: previous}); err == nil {
		other.Close()
		t.Fatal("old explicit profile accepted")
	}
	for name, value := range files {
		data, err := os.ReadFile(filepath.Join(previous, name))
		if err != nil || string(data) != value {
			t.Fatalf("changed previous %s: %s, %v", name, data, err)
		}
	}
}
