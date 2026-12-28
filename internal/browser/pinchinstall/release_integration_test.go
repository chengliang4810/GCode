//go:build integration

package pinchinstall

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Opt in with the official executable, checksums.txt and PinchTab-LICENSE.txt.
// The download and all writes stay under a separate, disposable test directory.
func TestOfficialInstall(t *testing.T) {
	source := os.Getenv("GCODE_PINCHTAB_TEST_RELEASE_DIR")
	if source == "" {
		t.Skip("set GCODE_PINCHTAB_TEST_RELEASE_DIR for the official release test")
	}
	dir := t.TempDir()
	if rel, err := filepath.Rel(source, dir); err != nil || !filepath.IsLocal(rel) {
		t.Fatal("set the test temporary directory under GCODE_PINCHTAB_TEST_RELEASE_DIR")
	}
	manifest, err := os.ReadFile(filepath.Join(source, "checksums.txt"))
	if err != nil || string(manifest) != pinnedManifest(t) {
		t.Fatalf("release checksums differ: %v", err)
	}
	wantLicense, err := os.ReadFile(filepath.Join(source, "PinchTab-LICENSE.txt"))
	if err != nil || string(wantLicense) != license {
		t.Fatalf("embedded license differs: %v", err)
	}
	binary := filepath.Join(source, executableName())
	want, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "")
	t.Setenv("GCODE_PINCHTAB", binary)
	if got, err := Ensure(t.Context(), dir); err != nil || got != binary {
		t.Fatalf("explicit release: %q, %v", got, err)
	}
	t.Setenv("GCODE_PINCHTAB", "")
	a, err := release(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := a.locate(dir, filepath.Join(source, "GCode")); err != nil || got != binary {
		t.Fatalf("adjacent release: %q, %v", got, err)
	}
	t.Setenv("PATH", source)
	if got, err := Ensure(t.Context(), dir); err != nil || got != binary {
		t.Fatalf("PATH release: %q, %v", got, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("Ensure installed despite existing executable: %v, %v", entries, err)
	}
	t.Setenv("PATH", "")
	path, err := Ensure(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dir, cacheDir(), executableName()) {
		t.Fatalf("unexpected install location: %s", path)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("download differs from official binary: %v", err)
	}
	notice, err := os.ReadFile(filepath.Join(filepath.Dir(path), licenseName))
	if err != nil || !bytes.Equal(notice, wantLicense) {
		t.Fatalf("installed license differs from official release: %v", err)
	}
	t.Setenv("PATH", source)
	if p, err := Locate(dir); err != nil || p != path {
		t.Fatalf("installed release: %q, %v", p, err)
	}
	t.Setenv("GCODE_PINCHTAB", binary)
	if p, err := Ensure(t.Context(), dir); err != nil || p != binary {
		t.Fatalf("explicit override of local release: %q, %v", p, err)
	}
	t.Setenv("GCODE_PINCHTAB", "")
	t.Setenv("PATH", "")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := Install(t.Context(), dir); err != nil || p != path {
		t.Fatalf("second install: %q, %v", p, err)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("replaced a verified binary: %v", err)
	}
	t.Logf("verified %s/%s, %d bytes, no execution", runtime.GOOS, runtime.GOARCH, len(got))
	got[len(got)-1] ^= 1
	if err := os.WriteFile(path, got, 0700); err != nil {
		t.Fatal(err)
	}
	if p, err := Locate(dir); err == nil || p != "" {
		t.Fatalf("damaged release accepted: %q", p)
	}
	t.Setenv("GCODE_PINCHTAB", path)
	if p, err := Locate(dir); err == nil || p != "" {
		t.Fatalf("explicit path bypassed release checksum: %q", p)
	}
}

func BenchmarkLocatePinned(b *testing.B) {
	source := os.Getenv("GCODE_PINCHTAB_TEST_RELEASE_DIR")
	if source == "" {
		b.Skip("set GCODE_PINCHTAB_TEST_RELEASE_DIR to measure a verified cache hit")
	}
	dir := b.TempDir()
	b.Setenv("PATH", "")
	b.Setenv("GCODE_PINCHTAB", "")
	data, err := os.ReadFile(filepath.Join(source, executableName()))
	if err != nil {
		b.Fatal(err)
	}
	root, err := openCache(dir, true)
	if err != nil {
		b.Fatal(err)
	}
	defer root.Close()
	if err := root.WriteFile(executableName(), data, 0700); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := Locate(dir); err != nil {
			b.Fatal(err)
		}
	}
}
