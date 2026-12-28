package pinchinstall

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestLocateDoesNotInstallOrSearchWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(t.TempDir())
	t.Setenv("GCODE_PINCHTAB", "")
	t.Setenv("PATH", strings.Join([]string{"", ".", "relative", "../other"}, string(os.PathListSeparator)))
	if err := os.WriteFile(executableName(), []byte("not a program"), 0700); err != nil {
		t.Fatal(err)
	}
	if got, err := Locate(dir); got != "" || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing pinchtab: %q, %v", got, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("lookup wrote to store: %v, %v", entries, err)
	}
	if _, err := Locate("."); err == nil {
		t.Fatal("accepted relative store")
	}
	if _, err := Locate(dir + "/../store"); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatal("accepted store with parent traversal")
	}
	if _, err := Install(t.Context(), ""); err == nil {
		t.Fatal("accepted empty store")
	}
}

func TestCacheMustUseRealDirectoriesAndFiles(t *testing.T) {
	t.Setenv("GCODE_PINCHTAB", "")
	t.Setenv("PATH", "")
	for _, part := range []string{"tools", cacheDir(), filepath.Join(cacheDir(), executableName())} {
		t.Run(part, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, part)
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				t.Fatal(err)
			}
			outside := t.TempDir()
			if filepath.Base(part) == executableName() {
				outside = filepath.Join(outside, executableName())
				if err := os.WriteFile(outside, []byte(payload), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(outside, target); err != nil {
				const privilegeNotHeld = syscall.Errno(1314)
				if runtime.GOOS == "windows" && (errors.Is(err, privilegeNotHeld) || errors.Is(err, os.ErrPermission)) {
					t.Skipf("symlink permission unavailable: %v", err)
				}
				t.Fatal(err)
			}
			if got, err := testAsset().locate(dir, ""); got != "" || !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("located linked cache: %q, %v", got, err)
			}
			tr := localRelease(t, func(w http.ResponseWriter, r *http.Request) {
				t.Error("downloading into a linked cache")
				w.WriteHeader(http.StatusConflict)
			})
			if got, err := testAsset().install(t.Context(), dir, tr); err == nil || got != "" {
				t.Fatalf("installed into linked cache: %q, %v", got, err)
			}
			if info, err := os.Lstat(target); err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("replaced a link: %v, %v", info, err)
			}
		})
	}
}

func TestLocateRejectsInvalidOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", "")
	script := filepath.Join(dir, executableName())
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	other, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"pinchtab", ".", dir, script, script + " --version", other, script + "\n"} {
		t.Setenv("GCODE_PINCHTAB", path)
		if got, err := Locate(dir); got != "" || err == nil || !strings.Contains(err.Error(), "GCODE_PINCHTAB") {
			t.Errorf("override %q: %q, %v", path, got, err)
		}
	}
	t.Setenv("GCODE_PINCHTAB", filepath.Join(dir, "missing", executableName()))
	if _, err := Locate(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing override: %v", err)
	}
	if runtime.GOOS == "windows" {
		for _, path := range []string{"C:pinchtab.exe", "//server/share/pinchtab.exe", "//./pipe/value", script + ":x.exe"} {
			if absolutePath(path) {
				t.Errorf("accepted %q", path)
			}
		}
	}
}

func TestLocateSearchOrder(t *testing.T) {
	dir, app, bin := t.TempDir(), t.TempDir(), t.TempDir()
	t.Chdir(t.TempDir())
	t.Setenv("GCODE_PINCHTAB", "")
	path := strings.Join([]string{".", "relative", bin}, string(os.PathListSeparator))
	t.Setenv("PATH", path)
	a := testAsset()
	name := executableName()
	cache := filepath.Join(dir, cacheDir())
	if err := os.MkdirAll(cache, 0700); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{".", bin, app, cache} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(payload), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, folder := range []string{cache, app, bin} {
		want := filepath.Join(folder, name)
		if got, err := a.locate(dir, filepath.Join(app, "gcode")); err != nil || got != want {
			t.Fatalf("wanted %q, got %q, %v", want, got, err)
		}
		if err := os.WriteFile(want, []byte(strings.Repeat("x", len(payload))), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := a.locate(dir, filepath.Join(app, "gcode")); got != "" || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("accepted damaged file or relative PATH: %q, %v", got, err)
	}
	if os.Getenv("PATH") != path {
		t.Fatal("lookup changed PATH")
	}
}

func BenchmarkLocateMissing(b *testing.B) {
	dir := b.TempDir()
	var paths []string
	for i := range 40 {
		path := filepath.Join(dir, strconv.Itoa(i))
		if err := os.Mkdir(path, 0700); err != nil {
			b.Fatal(err)
		}
		paths = append(paths, path)
	}
	b.Setenv("PATH", strings.Join(paths, string(os.PathListSeparator)))
	b.Setenv("GCODE_PINCHTAB", "")
	for b.Loop() {
		if _, err := Locate(dir); !errors.Is(err, os.ErrNotExist) {
			b.Fatal(err)
		}
	}
}
