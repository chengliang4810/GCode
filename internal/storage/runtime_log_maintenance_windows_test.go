package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestRuntimeLogArchiveRemovalFailureDoesNotPreventOpen(t *testing.T) {
	store := runtimeTestStore(t)
	archive := filepath.Join(store.Directory(), "logs", "gcode-blocked.log")
	if err := os.MkdirAll(filepath.Dir(archive), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive, []byte("archive"), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-30 * 24 * time.Hour)
	if err := os.Chtimes(archive, old, old); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(archive)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	output, err := OpenRuntimeLog(store)
	if err != nil {
		t.Fatalf("archive cleanup prevented startup: %v", err)
	}
	if _, err := output.Write([]byte("active log works\n")); err != nil {
		t.Fatal(err)
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(store.Directory(), "logs", runtimeLogFile))
	if err != nil || !strings.Contains(string(data), "archive cleanup") || !strings.Contains(string(data), "active log works") {
		t.Fatalf("active log or maintenance warning missing: %q %v", data, err)
	}
}
