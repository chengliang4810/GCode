package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/diagnostics"
)

func TestLogSpaceThresholdsAndRecovery(t *testing.T) {
	state := diagnostics.DiskNormal
	for _, sample := range []struct {
		free uint64
		want diagnostics.DiskState
	}{
		{1 << 30, diagnostics.DiskNormal}, {1<<30 - 1, diagnostics.DiskLimited},
		{256<<20 + 1, diagnostics.DiskLimited}, {256 << 20, diagnostics.DiskPaused},
		{0, diagnostics.DiskPaused}, {512<<20 - 1, diagnostics.DiskPaused},
		{512 << 20, diagnostics.DiskLimited}, {1 << 30, diagnostics.DiskNormal},
	} {
		state = diskState(state, sample.free)
		if state != sample.want {
			t.Fatalf("%d bytes: got %s, want %s", sample.free, state, sample.want)
		}
	}
	store := runtimeTestStore(t)
	v := store.logVolume(store.ActiveRootID())
	if got := store.checkLogSpace(v, filepath.Join(store.Directory(), "missing"), 0, true); got != diagnostics.DiskUnknown || canLog(got) {
		t.Fatalf("unexpected state on unavailable disk: %s", got)
	}
	if !store.AllowModelCapture() {
		t.Fatal("recording did not resume after a successful probe")
	}
	v.available = pauseLogSpace + 2
	if got := store.checkLogSpace(v, store.Directory(), 2, false); got != diagnostics.DiskPaused {
		t.Fatalf("projected write through reserve: %s", got)
	}
}

func TestLogSpaceWriteFailureAndLazyReopen(t *testing.T) {
	store := runtimeTestStore(t)
	id := store.ActiveRootID()
	v := store.logVolume(id)
	if err := store.logWriteError(v, os.ErrPermission); !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
	for _, full := range diskFullErrors {
		err := store.logWriteError(v, &os.PathError{Op: "write", Err: full})
		if !errors.Is(err, diagnostics.ErrLogSpace) || store.LogDiskState() != diagnostics.DiskPaused || store.AllowModelCapture() {
			t.Fatalf("did not pause on %v", full)
		}
	}
	if err := store.CheckProfileSpace(10); !errors.Is(err, diagnostics.ErrLogSpace) {
		t.Fatalf("profile: %v", err)
	}
	w, err := OpenRuntimeLog(store)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if second, err := OpenRuntimeLog(store); err == nil {
		_ = second.Close()
		t.Fatal("two paused log writers accepted")
	}
	if n, err := w.Write([]byte("drop")); err != nil || n != 4 {
		t.Fatalf("paused write: %d %v", n, err)
	}
	if err := AppendDiagnosticLog(store, "model", "gcode", []byte("drop")); err != nil {
		t.Fatal(err)
	}
	if err := AppendSessionLog(store, id, "session-abc123def456", []byte("drop")); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveModelCapture(diagnostics.Capture{RequestID: "example", Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"logs", modelWire} {
		if _, err := os.Stat(filepath.Join(store.Directory(), dir)); !os.IsNotExist(err) {
			t.Fatalf("created %s while paused: %v", dir, err)
		}
	}
	v.retryAfter = time.Time{}
	v.nextProbe = time.Time{}
	if _, err := w.Write([]byte("resumed")); err != nil {
		t.Fatal(err)
	}
	if body, err := os.ReadFile(filepath.Join(store.Directory(), "logs", runtimeLogFile)); err != nil || string(body) != "resumed" {
		t.Fatalf("resumed log %q: %v", body, err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	replacement, err := OpenRuntimeLog(store)
	if err != nil {
		t.Fatal(err)
	}
	if err := replacement.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestLogMaintenanceRespondsToDiskFull(t *testing.T) {
	store := runtimeTestStore(t)
	if err := PrepareRuntime(store); err != nil {
		t.Fatal(err)
	}
	path := runtimeTestFile(t, store.Directory(), "logs/model/gcode.log", "recent", time.Now())
	old := runtimeTestFile(t, store.Directory(), "logs/model/gcode-test.txt", "keep", time.Now())
	expired := runtimeTestFile(t, store.Directory(), "logs/gcode-expired.log", "old", time.Now().Add(-15*24*time.Hour))
	ctx, cancel := context.WithCancel(t.Context())
	failures := StartRuntimeMaintenance(ctx, store)
	defer func() {
		cancel()
		for err := range failures {
			t.Error(err)
		}
	}()
	waitRemoved := func(name string) {
		t.Helper()
		timeout := time.After(5 * time.Second)
		for {
			if _, err := os.Stat(name); os.IsNotExist(err) {
				return
			}
			select {
			case err := <-failures:
				t.Fatal(err)
			case <-timeout:
				t.Fatalf("maintenance did not remove %s", name)
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	waitRemoved(expired)
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if err := store.ProfileWriteError(diskFullErrors[0]); !errors.Is(err, diagnostics.ErrLogSpace) {
		t.Fatal(err)
	}
	waitRemoved(path)
	if data, err := os.ReadFile(old); err != nil || string(data) != "keep" {
		t.Fatalf("unexpected cleanup: %v", err)
	}
}
