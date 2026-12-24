package applog

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"slices"
	"strings"
	"sync"
	"time"

	"gcode/internal/storage"
)

const profileDuration = 15 * time.Second
const profileBudget = 64 << 20
const profileRetention = 4

var profileMu sync.Mutex

// CapturePerformance records allocation stacks, a GC-confirmed heap, goroutine
// stacks and 15 seconds of CPU samples. It exposes no HTTP listener and never
// copies conversation text or credentials into a diagnostic manifest.
func CapturePerformance(ctx context.Context, store *storage.Store) (string, error) {
	return capturePerformance(ctx, store, profileDuration)
}

func capturePerformance(ctx context.Context, store *storage.Store, duration time.Duration) (result string, resultErr error) {
	if !profileMu.TryLock() {
		return "", errors.New("a performance capture is already running")
	}
	defer profileMu.Unlock()
	writePerformance(map[string]any{"event": "capture_started", "pid": os.Getpid(), "time": time.Now().UTC()})
	defer func() {
		if resultErr != nil {
			writePerformance(map[string]any{"event": "capture_failed", "pid": os.Getpid(), "error": resultErr.Error()})
		}
	}()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := store.CheckProfileSpace(0); err != nil {
		return "", err
	}
	defer func() {
		if resultErr != nil {
			resultErr = store.ProfileWriteError(resultErr)
		}
	}()
	root, err := storage.OpenPerformanceDirectory(store)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := pruneProfiles(root, profileRetention-1); err != nil {
		return "", err
	}
	name := "capture-" + time.Now().UTC().Format("20060102T150405.000000000Z") + "-" + strings.ToLower(rand.Text())
	if err := storage.MkdirRoot(root, name, 0700); err != nil {
		return "", err
	}
	dir, err := root.OpenRoot(name)
	if err != nil {
		return "", err
	}
	defer func() {
		_ = dir.Close()
		if resultErr != nil {
			resultErr = errors.Join(resultErr, root.RemoveAll(name))
		}
	}()
	budget := &profileWriter{store: store, remaining: profileBudget}
	write := func(name string, fn func(io.Writer) error) error {
		f, err := dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		budget.writer = f
		err = fn(budget)
		return errors.Join(err, f.Close())
	}
	r := newPerformanceRecorder()
	before := r.read("capture_before_gc")
	writePerformance(before)
	if err := write("heap-before.pprof", func(w io.Writer) error { return pprof.Lookup("heap").WriteTo(w, 0) }); err != nil {
		return "", err
	}
	runtime.GC()
	after := r.read("capture_after_gc")
	writePerformance(after)
	if err := write("heap-after-gc.pprof", pprof.WriteHeapProfile); err != nil {
		return "", err
	}
	if err := write("goroutine.pprof", func(w io.Writer) error { return pprof.Lookup("goroutine").WriteTo(w, 0) }); err != nil {
		return "", err
	}
	started := time.Now()
	if err := write("cpu.pprof", func(w io.Writer) error {
		if err := pprof.StartCPUProfile(w); err != nil {
			return err
		}
		defer pprof.StopCPUProfile()
		timer := time.NewTimer(duration)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	}); err != nil {
		return "", err
	}
	if budget.err != nil {
		return "", budget.err
	}
	manifest := map[string]any{"schema_version": 1, "pid": os.Getpid(), "go_version": runtime.Version(), "before": before, "after_gc": after, "after_cpu": r.read("capture_finished"), "cpu_duration_seconds": time.Since(started).Seconds()}
	if err := write("summary.json", func(w io.Writer) error { return json.NewEncoder(w).Encode(manifest) }); err != nil {
		return "", err
	}
	result = filepath.Join(store.Directory(), "logs", "performance", name)
	writePerformance(map[string]any{"event": "capture_saved", "pid": os.Getpid(), "directory": result})
	return result, nil
}

// profileWriter bounds the combined output even when a runtime profile writer
// suppresses an underlying write error (the CPU profiler does so).
type profileWriter struct {
	store     *storage.Store
	writer    io.Writer
	remaining int64
	err       error
}

func (w *profileWriter) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if int64(len(p)) > w.remaining {
		w.err = errors.New("performance capture exceeds 64 MiB")
		return 0, w.err
	}
	if w.err = w.store.CheckProfileSpace(len(p)); w.err != nil {
		return 0, w.err
	}
	n, err := w.writer.Write(p)
	w.remaining -= int64(n)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	w.err = err
	return n, err
}

func pruneProfiles(root *os.Root, keep int) error {
	f, err := root.Open(".")
	if err != nil {
		return err
	}
	entries, err := f.ReadDir(-1)
	_ = f.Close()
	if err != nil {
		return err
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "capture-") {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	for _, name := range names[:max(0, len(names)-keep)] {
		if err := root.RemoveAll(name); err != nil {
			return fmt.Errorf("remove old performance capture: %w", err)
		}
	}
	return nil
}
