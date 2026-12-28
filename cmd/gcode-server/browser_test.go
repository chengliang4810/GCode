package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/browser/pinchinstall"
)

func TestInstallBrowserRejectsUnexpectedArgs(t *testing.T) {
	t.Setenv("GCODE_PINCHTAB", filepath.Join(t.TempDir(), "missing.exe"))
	root := t.TempDir()
	for _, args := range [][]string{{"--data-dir", root, "extra"}, {"--data-dir", root}} {
		if err := installBrowser(args, new(bytes.Buffer)); err == nil {
			t.Fatal("unexpected installation success")
		}
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatal("installation initialized an unrelated server profile", err)
	}
}

func TestInstallBrowserReusesVerifiedExecutable(t *testing.T) {
	path := os.Getenv("GCODE_TEST_PINCHTAB")
	if path == "" {
		t.Skip("set GCODE_TEST_PINCHTAB to a pinned official release")
	}
	t.Setenv("GCODE_PINCHTAB", path)
	t.Setenv("GCODE_CHROME", os.Getenv("GCODE_TEST_CHROME"))
	root := filepath.Join(t.TempDir(), "new")
	args := []string{"--data-dir", root}
	var out bytes.Buffer
	if err := installBrowser(args, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), pinchinstall.Version) || !strings.Contains(out.String(), filepath.Clean(path)) {
		t.Fatal("missing detected release")
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatal("existing executable should not be copied or start a host", err)
	}
	t.Setenv("GCODE_CHROME", filepath.Join(root, "missing.exe"))
	if err := installBrowser(args, &out); err == nil || !strings.Contains(err.Error(), "GCODE_CHROME") {
		t.Fatal("missing browser was not reported")
	}
}
