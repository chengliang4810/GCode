package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCollectResultsRequiresActualDesktopPassEvents(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input string
		want  []string
	}{
		{"package pass alone", `{"Action":"pass","Package":"gcode/internal/e2e"}`, []string{}},
		{"skipped test", `{"Action":"skip","Test":"TestDesktopNoDisplay"}`, []string{}},
		{"unrelated pass", `{"Action":"pass","Test":"TestHelper"}`, []string{}},
		{"subtest alone", `{"Action":"pass","Test":"TestDesktopSettings/subtest"}`, []string{}},
		{"desktop pass", `{"Action":"pass","Test":"TestDesktopSettings"}`, []string{"TestDesktopSettings"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := collectResults(strings.NewReader(tc.input), &bytes.Buffer{})
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("passed=%v, err=%v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestCollectResultsPreservesOutputAndRejectsCorruptStream(t *testing.T) {
	var output bytes.Buffer
	passed, err := collectResults(strings.NewReader(
		"{\"Action\":\"output\",\"Output\":\"native test output\\n\"}\n"+
			"{\"Action\":\"pass\",\"Test\":\"TestDesktopSettings\"}\n"+
			"{\"Action\":\"pass\",\"Test\":\"TestDesktopSettings\"}\n"), &output)
	if err != nil || output.String() != "native test output\n" || len(passed) != 1 {
		t.Fatalf("passed=%v, output=%q, err=%v", passed, output.String(), err)
	}
	if _, err := collectResults(strings.NewReader(`{"Action":`), &output); err == nil {
		t.Fatal("truncated event stream accepted")
	}
}

func TestEvidenceDirectoryStaysInCheckout(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got, err := evidenceDirectory(root, filepath.Join("output", "native tests"))
	if err != nil || got != filepath.Join(root, "output", "native tests") {
		t.Fatalf("directory=%q err=%v", got, err)
	}
	for _, outside := range []string{"../outside", root + "-other"} {
		if _, err := evidenceDirectory(root, outside); err == nil {
			t.Fatalf("outside directory %q accepted", outside)
		}
	}
}

func TestEvidenceDirectoryRejectsEscapingSymlink(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "linked-output")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Skipf("directory symlink unavailable: %v", err)
	}
	if _, err := evidenceDirectory(root, filepath.Join(link, "evidence")); err == nil {
		t.Fatal("output through an external symlink accepted")
	}
}

func TestEvidenceDirectoryDefaultsToTemporaryEvidenceRoot(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got, err := evidenceDirectory(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(defaultEvidenceDir()); err == nil && !within(resolved, got) {
		t.Fatalf("default evidence directory %q is outside %q", got, resolved)
	}
	if !within(got, got) || within(root, got) {
		t.Fatalf("default evidence directory %q leaked into the checkout %q", got, root)
	}
	for _, outside := range []string{filepath.Join(os.TempDir(), "gcode-e2e-other")} {
		if _, err := evidenceDirectory(root, outside); err == nil {
			t.Fatalf("arbitrary absolute directory %q accepted", outside)
		}
	}
}

func TestPruneRunsKeepsNewestRunsOnly(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"20261214-100000-1", "20261214-110000-2", "20261214-120000-3",
		"20261214-130000-4", "20261214-140000-5", "handwritten-notes",
	} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"20261214-100000-1", "20261214-110000-2", "20261214-120000-3", "20261214-130000-4", "20261214-140000-5"} {
		if err := os.WriteFile(filepath.Join(dir, name, completedMarker), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"20261213-090000-8", "20261213-090001-9"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name, "notes.txt"), []byte("keep"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "20261213-090001-9", completedMarker), []byte("20261213-090001-0"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := pruneRuns(dir, 2); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var remaining []string
	for _, entry := range entries {
		remaining = append(remaining, entry.Name())
	}
	want := []string{"20261213-090000-8", "20261213-090001-9", "20261214-130000-4", "20261214-140000-5", "handwritten-notes"}
	if !reflect.DeepEqual(remaining, want) {
		t.Fatalf("remaining=%v; want %v", remaining, want)
	}
}

func TestPlatformBuildArguments(t *testing.T) {
	for _, goos := range []string{"windows", "linux", "darwin"} {
		t.Run(goos, func(t *testing.T) {
			flags := linkerFlags(goos, "-X mygo.stamp=value")
			windows := goos == "windows"
			if strings.Contains(flags, "-H=windowsgui") != windows || strings.HasSuffix(binaryName(goos), ".exe") != windows {
				t.Fatalf("%s binary=%q flags=%q", goos, binaryName(goos), flags)
			}
			if !strings.Contains(flags, "-X mygo.stamp=value") {
				t.Fatal("framework stamp lost")
			}
		})
	}
}

func TestTestEnvironmentOverridesOnlyChildConfiguration(t *testing.T) {
	original := []string{"PATH=tools", "GCODE_E2E_BINARY=old", "gcode_e2e_artifacts=old", "gcode_e2e_headless=1"}
	got := testEnvironment(original, "new binary", "new artifacts")
	want := []string{"PATH=tools", "GCODE_E2E_BINARY=new binary", "GCODE_E2E_ARTIFACTS=new artifacts"}
	if !reflect.DeepEqual(got, want) || original[1] != "GCODE_E2E_BINARY=old" {
		t.Fatalf("environment=%v original=%v", got, original)
	}
}
