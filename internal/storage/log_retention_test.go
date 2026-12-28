package storage

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gcode/internal/diagnostics"
)

func TestLogRetentionProtectsBusinessDataAndUserFiles(t *testing.T) {
	s := runtimeTestStore(t)
	now := time.Now()
	old := now.Add(-48 * time.Hour)
	preserve := []string{
		"logs/gcode.log", "logs/audit/gcode.log", "logs/performance/capture-user/heap.pprof",
		"logs/automation/personal.log", "logs/session/unrelated.log", "logs/session/projectnotes.log", "sessions/abc012345678/session.jsonl", "logs/model/other.log", "logs/diagnostics.zip",
		"sessions/session-012345abcdef/session.jsonl", "credentials.json", "model-wire/notes/request.json",
		"model-wire/call-manual/request.json", "model-wire/call-manual/notes.txt",
	}
	for _, name := range preserve {
		runtimeTestFile(t, s.Directory(), name, "keep", old)
	}
	if err := os.Chtimes(filepath.Join(s.Directory(), modelWire, "call-manual"), old, old); err != nil {
		t.Fatal(err)
	}
	stale := []string{
		"logs/gcode-archive.log", "logs/session/session-012345abcdef.log", "logs/session/abc012345678.log", "logs/automation/automation-" + strings.Repeat("a", 26) + ".log",
		"logs/model/gcode.log", "logs/storage/gcode.log", "logs/performance/gcode.log",
		"model-wire/.pending-call-interrupted/request.json",
	}
	for _, name := range stale {
		runtimeTestFile(t, s.Directory(), name, "log", old)
	}
	// Pin the pending directory's time so Windows enumeration and Lstat
	// agree. Interrupted captures must be removed even when still recent.
	if err := os.Chtimes(filepath.Join(s.Directory(), modelWire, ".pending-call-interrupted"), now, now); err != nil {
		t.Fatal(err)
	}
	runtimeTestFile(t, s.Directory(), "logs/connection/gcode.log", "current", now)
	root, id, err := openRuntimeRoot(s)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	v := s.logVolume(id)
	if err := pruneRootLogs(root, v, diagnostics.DiskLimited, now, nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range stale {
		if _, err := root.Stat(name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("obsolete %s: %v", name, err)
		}
	}
	if data, err := root.ReadFile("logs/connection/gcode.log"); err != nil || string(data) != "current" {
		t.Fatalf("recent category: %v", err)
	}
	if err := pruneRootLogs(root, v, diagnostics.DiskPaused, now, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Stat("logs/connection/gcode.log"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("retained category: %v", err)
	}
	for _, name := range preserve {
		if data, err := root.ReadFile(name); err != nil || string(data) != "keep" {
			t.Errorf("cleaned unrelated file %s: %v", name, err)
		}
	}
}

func TestLogRetentionNeverFollowsCaptureAndCategoryLinks(t *testing.T) {
	s := runtimeTestStore(t)
	old := time.Now().Add(-48 * time.Hour)
	target := runtimeTestFile(t, t.TempDir(), "request.json", "private", old)
	folder := filepath.Join(s.Directory(), modelWire, "call-linked")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(folder, "request.json")); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}
	if err := os.Chtimes(folder, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(target), filepath.Join(s.Directory(), modelWire, "call-directory")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(s.Directory(), "logs", "model"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(s.Directory(), "logs", "model", "gcode.log")); err != nil {
		t.Fatal(err)
	}
	root, id, err := openRuntimeRoot(s)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := pruneRootLogs(root, s.logVolume(id), diagnostics.DiskPaused, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "private" {
		t.Fatalf("target changed: %v", err)
	}
	for _, name := range []string{"logs/model/gcode.log", "model-wire/call-linked/request.json", "model-wire/call-directory"} {
		if info, err := root.Lstat(name); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("removed link %s: %v", name, err)
		}
	}
}

func TestModelCaptureRollingDayPaginationAndConcurrentCleanup(t *testing.T) {
	s := runtimeTestStore(t)
	wire := filepath.Join(s.Directory(), modelWire)
	now := time.Now()
	ctx := t.Context()
	redactor := diagnostics.NewRedactor()
	metadata, err := json.Marshal(diagnostics.ModelRequest{CreatedAt: now, Attempt: 1})
	if err != nil {
		t.Fatal(err)
	}
	const count = 2*diagnostics.RequestsPerPage + 2
	var work sync.WaitGroup
	for i := range count {
		work.Go(func() {
			err := s.SaveModelCapture(diagnostics.Capture{RequestID: fmt.Sprintf("req%02d", i), Attempt: 1, Request: []byte(fmt.Sprintf(`{"value":%d}`, i)), Response: []byte("data: [DONE]\n"), Metadata: metadata})
			if err != nil {
				t.Error(err)
			}
		})
	}
	work.Go(func() {
		if err := PruneRuntime(s); err != nil {
			t.Error(err)
		}
	})
	work.Wait()
	items, err := os.ReadDir(wire)
	if err != nil || len(items) != count {
		t.Fatalf("stored %d records: %v", len(items), err)
	}
	for i, item := range items {
		folder := filepath.Join(wire, item.Name())
		files, err := os.ReadDir(folder)
		if err != nil || len(files) != 3 || !strings.HasPrefix(item.Name(), "call-") {
			t.Fatalf("incomplete group %s: %v", folder, err)
		}
		modified := now.Add(-time.Duration(count-i) * time.Minute)
		if i == 0 {
			modified = now.Add(-24 * time.Hour)
		}
		if i == 1 {
			modified = now.Add(-24*time.Hour + time.Minute)
		}
		if err := os.Chtimes(folder, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	first, err := diagnostics.ListRequests(ctx, s.Directory(), redactor, diagnostics.RequestQuery{})
	if err != nil || first.Pages != 3 || len(first.Records) != 20 {
		t.Fatalf("first page: %d of %d pages: %v", len(first.Records), first.Pages, err)
	}
	if _, err := diagnostics.ReadRequest(ctx, s.Directory(), items[0].Name(), diagnostics.Raw, redactor); err == nil {
		t.Fatal("expired capture readable before cleanup")
	}
	if err := PruneRuntime(s); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(wire, items[0].Name())); !os.IsNotExist(err) {
		t.Fatalf("expired capture survived: %v", err)
	}
	if err := s.SaveModelCapture(diagnostics.Capture{RequestID: "latest", Attempt: 1, Request: []byte("{}"), Response: []byte("done"), Metadata: metadata}); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for i := range first.Pages {
		page, err := diagnostics.ListRequests(ctx, s.Directory(), redactor, diagnostics.RequestQuery{Page: i, Until: first.Until})
		if err != nil || page.Page != i {
			t.Fatalf("page %d: %v", i, err)
		}
		for _, r := range page.Records {
			if ids[r.ID] || strings.HasPrefix(r.ID, "call-latest-") {
				t.Fatalf("new request shifted page %d: %s", i, r.ID)
			}
			ids[r.ID] = true
		}
	}
	if len(ids) != count-1 || !ids[items[1].Name()] {
		t.Fatalf("missing records: %d", len(ids))
	}
	data, err := diagnostics.ReadRequest(ctx, s.Directory(), items[1].Name(), diagnostics.Raw, redactor)
	if err != nil || !strings.Contains(data, `"value":1`) {
		t.Fatalf("could not read oldest: %q %v", data, err)
	}
	archive, err := diagnostics.Export(ctx, s.Directory(), diagnostics.Summary{}, redactor)
	if err != nil {
		t.Fatal(err)
	}
	files, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	if len(files.File) != count*3+1 {
		t.Fatalf("export stopped before the end of the 24 hour window: %d files", len(files.File))
	}
}
