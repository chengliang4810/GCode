package storage

import (
	"gcode/internal/testenv"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProbeReadOnlyNeverMutatesTheEntry(t *testing.T) {
	t.Run("missing directory", func(t *testing.T) {
		home := t.TempDir()
		probe, err := ProbeReadOnly(Options{Home: home})
		if err != nil {
			t.Fatal(err)
		}
		if probe.ConfigExists || probe.Healthy() {
			t.Fatalf("a missing entry must be reported as a problem: %+v", probe)
		}
		if _, err := os.Stat(filepath.Join(home, ".gcode")); !os.IsNotExist(err) {
			t.Fatal("the probe created the configuration directory")
		}
	})

	t.Run("initialised entry", func(t *testing.T) {
		directory := t.TempDir()
		store, err := Open(Options{Directory: directory})
		if err != nil {
			t.Fatal(err)
		}
		dataRoot := store.Directory()
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		if err := WriteJSON(filepath.Join(directory, "credentials.json"), map[string]any{}); err != nil {
			t.Fatal(err)
		}
		before := testenv.DirectoryFingerprint(t, directory)
		probe, err := ProbeReadOnly(Options{Directory: directory})
		if err != nil {
			t.Fatal(err)
		}
		if !probe.Healthy() {
			t.Fatalf("a healthy entry reported problems: %s", probe.ProblemText())
		}
		if probe.ActiveRootDirectory != dataRoot || !probe.ActiveRootAvailable {
			t.Fatalf("probe lost facts about the entry: %+v", probe)
		}
		if probe.InUse {
			t.Fatal("a closed store must not look in use")
		}
		after := testenv.DirectoryFingerprint(t, directory)
		if before != after {
			t.Fatal("verification mutated the configuration entry")
		}
	})

	t.Run("entry in use", func(t *testing.T) {
		directory := t.TempDir()
		store, err := Open(Options{Directory: directory})
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		probe, err := ProbeReadOnly(Options{Directory: directory})
		if err != nil {
			t.Fatal(err)
		}
		if !probe.InUse {
			t.Fatalf("a held entry must report inUse: %+v", probe)
		}
		if !probe.Healthy() {
			t.Fatalf("being in use is not a defect: %s", probe.ProblemText())
		}
	})
}

func TestProbeReportsUnsupportedLocationVersion(t *testing.T) {
	directory := t.TempDir()
	store, err := Open(Options{Directory: directory})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := WriteJSONBytes(filepath.Join(directory, locationFile), []byte(`{"version":99,"activeRootId":"x","roots":[]}`)); err != nil {
		t.Fatal(err)
	}
	probe, err := ProbeReadOnly(Options{Directory: directory})
	if err != nil {
		t.Fatal(err)
	}
	if probe.Healthy() || probe.LocationVersion != 99 {
		t.Fatalf("an unsupported version must be reported: %+v", probe)
	}
}

func TestProbeReportsCurrentCredentialFiles(t *testing.T) {
	directory := t.TempDir()
	store, err := Open(Options{Directory: directory})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(directory, "host-signing-key.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		key := filepath.Join(directory, "credentials.json")
		if err := WriteJSON(key, map[string]any{}); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(key, 0644); err != nil {
			t.Fatal(err)
		}
	}
	probe, err := ProbeReadOnly(Options{Directory: directory})
	if err != nil {
		t.Fatal(err)
	}
	if probe.Healthy() || !strings.Contains(probe.ProblemText(), "host-signing-key.json") {
		t.Errorf("invalid host key went unnoticed: %+v", probe)
	}
	if runtime.GOOS != "windows" && !strings.Contains(probe.ProblemText(), "credentials.json") {
		t.Errorf("readable credentials went unnoticed: %+v", probe)
	}
}
