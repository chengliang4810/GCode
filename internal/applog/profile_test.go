package applog

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/storage"
)

func TestPerformanceCaptureWritesProfilesAndHonorsCancellation(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := capturePerformance(ctx, store, time.Millisecond); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled capture: %v", err)
	}
	dir, err := capturePerformance(t.Context(), store, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"heap-before.pprof", "heap-after-gc.pprof", "goroutine.pprof", "cpu.pprof"} {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		gz, err := gzip.NewReader(f)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(gz)
		_ = gz.Close()
		_ = f.Close()
		if err != nil || len(data) == 0 {
			t.Fatalf("profile %s: len=%d err=%v", name, len(data), err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	var summary map[string]json.RawMessage
	if err := json.Unmarshal(data, &summary); err != nil {
		t.Fatal(err)
	}
	if summary["before"] == nil || summary["after_gc"] == nil || summary["after_cpu"] == nil {
		t.Fatal("missing GC comparison")
	}
	root, err := storage.OpenPerformanceDirectory(store)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, name := range []string{"capture-20000101", "capture-20000102", "capture-20000103", "capture-20000104", "user-evidence"} {
		if err := storage.MkdirRoot(root, name, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := pruneProfiles(root, profileRetention); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Stat("capture-20000101"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old capture retained: %v", err)
	}
	if _, err := root.Stat("user-evidence"); err != nil {
		t.Fatalf("unrelated evidence removed: %v", err)
	}
	// Cancellation after the CPU profiler has started must also remove the
	// incomplete capture and release the process-wide profiler for another run.
	ctx, cancel = context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := capturePerformance(ctx, store, time.Minute); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("running cancellation: %v", err)
	}
	if _, err := capturePerformance(t.Context(), store, time.Millisecond); err != nil {
		t.Fatalf("profiler not released: %v", err)
	}
}

func TestPerformanceProfileBudgetRejectsOversizedAndFailedWrites(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var out bytes.Buffer
	w := profileWriter{store: store, writer: &out, remaining: 3}
	if _, err := w.Write([]byte("four")); err == nil || out.Len() != 0 {
		t.Fatal("oversized profile accepted")
	}
	if _, err := w.Write([]byte("x")); err == nil {
		t.Fatal("profile failure was not retained")
	}
	w = profileWriter{store: store, writer: failingConsole{io.ErrClosedPipe}, remaining: 10}
	if _, err := w.Write([]byte("x")); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("writer failure lost: %v", err)
	}
}
