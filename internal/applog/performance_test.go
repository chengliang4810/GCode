package applog

import (
	"bytes"
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"gcode/internal/storage"
)

func TestPerformanceRecorderStopsBeforeStorageCloses(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var output bytes.Buffer
	closeLog, err := StartRuntime(store, &output)
	if err != nil {
		t.Fatal(err)
	}
	defer closeLog()
	stop := StartPerformance()
	stop()
	stop()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	closeLog()
	for _, event := range []string{`"event":"performance_start"`, `"event":"startup"`, `"event":"shutdown"`} {
		if !strings.Contains(output.String(), event) {
			t.Fatalf("missing %s", event)
		}
	}
	if strings.Contains(output.String(), "runtime log write failed") {
		t.Fatal(output.String())
	}
}

func TestPerformanceSampleSeparatesProcessAndGoMemory(t *testing.T) {
	r := newPerformanceRecorder()
	s := r.read("test")
	if s.ProcessError != "" {
		t.Fatal(s.ProcessError)
	}
	if s.PID <= 0 || s.Go["/sched/goroutines:goroutines"].(uint64) == 0 || s.Go["/memory/classes/heap/objects:bytes"].(uint64) == 0 {
		t.Fatalf("missing runtime measurements: %+v", s)
	}
	if runtime.GOOS == "windows" && (s.Process.PrivateBytes == 0 || s.Process.WorkingSetBytes == 0 || s.Process.Threads == 0 || s.Process.Handles == 0) {
		t.Fatalf("missing Windows measurements: %+v", s.Process)
	}
	if _, err := json.Marshal(r.read("test")); err != nil {
		t.Fatal(err)
	}
}
