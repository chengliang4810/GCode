package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func BenchmarkDirectoryFingerprint(b *testing.B) {
	directory := b.TempDir()
	data := make([]byte, 4096)
	const count = 128
	for i := range count {
		if err := os.WriteFile(filepath.Join(directory, fmt.Sprintf("%d.json", i)), data, 0600); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, n, err := DirectoryFingerprint(directory); err != nil || n != count {
			b.Fatalf("fingerprinted %d files: %v", n, err)
		}
	}
}

// 探针只读：它在从未初始化、已初始化、被占用三种目录上都不能创建或改写文件。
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
		token := filepath.Join(directory, "server.json")
		if err := WriteJSONBytes(token, []byte(`{"token":"fixture-token-value-0123456789"}`)); err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" {
			if err := os.Chmod(token, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		before, files, err := DirectoryFingerprint(directory)
		if err != nil {
			t.Fatal(err)
		}
		if files == 0 {
			t.Fatal("fixture has no files to fingerprint")
		}
		probe, err := ProbeReadOnly(Options{Directory: directory})
		if err != nil {
			t.Fatal(err)
		}
		if !probe.Healthy() {
			t.Fatalf("a healthy entry reported problems: %s", probe.ProblemText())
		}
		if probe.ActiveRootDirectory != dataRoot || !probe.ActiveRootAvailable || !probe.TokenPresent {
			t.Fatalf("probe lost facts about the entry: %+v", probe)
		}
		if probe.InUse {
			t.Fatal("a closed store must not look in use")
		}
		after, _, err := DirectoryFingerprint(directory)
		if err != nil {
			t.Fatal(err)
		}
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

// 目录里的普通文件都参与指纹；权限印记变化会改变结论。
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
