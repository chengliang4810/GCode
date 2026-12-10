package applog

import (
	"encoding/json"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"sync"
	"time"

	"gcode/internal/appinfo"
)

const performanceInterval = 10 * time.Second

var performanceStarted = time.Now()

// ProcessUsage describes this process only; child processes are not included.
// CPUPercent uses one logical CPU as 100%, so it can exceed 100%.
type ProcessUsage struct {
	Supported           bool    `json:"supported"`
	WorkingSetBytes     uint64  `json:"working_set_bytes,omitempty"`
	PrivateBytes        uint64  `json:"private_bytes,omitempty"`
	PeakWorkingSetBytes uint64  `json:"peak_working_set_bytes,omitempty"`
	CPUSeconds          float64 `json:"cpu_seconds"`
	CPUPercent          float64 `json:"cpu_percent"`
	Handles             uint32  `json:"handles,omitempty"`
	Threads             uint32  `json:"threads,omitempty"`
	ReadBytes           uint64  `json:"read_bytes,omitempty"`
	WriteBytes          uint64  `json:"write_bytes,omitempty"`
}

type performanceSample struct {
	Event         string         `json:"event"`
	Time          time.Time      `json:"time"`
	PID           int            `json:"pid"`
	UptimeSeconds float64        `json:"uptime_seconds"`
	Process       ProcessUsage   `json:"process"`
	ProcessError  string         `json:"process_error,omitempty"`
	Go            map[string]any `json:"go"`
}

var performanceMetrics = []string{
	"/memory/classes/heap/objects:bytes", "/memory/classes/heap/free:bytes",
	"/memory/classes/heap/released:bytes", "/memory/classes/heap/unused:bytes",
	"/memory/classes/heap/stacks:bytes", "/memory/classes/os-stacks:bytes",
	"/memory/classes/total:bytes", "/gc/heap/live:bytes", "/gc/heap/goal:bytes",
	"/gc/heap/objects:objects", "/gc/heap/allocs:bytes", "/gc/heap/frees:bytes",
	"/gc/cycles/total:gc-cycles", "/cpu/classes/gc/total:cpu-seconds",
	"/cpu/classes/scavenge/total:cpu-seconds", "/sched/goroutines:goroutines",
	"/sched/gomaxprocs:threads", "/gc/gomemlimit:bytes",
}

type performanceRecorder struct {
	started     time.Time
	previous    time.Time
	previousCPU float64
	samples     []metrics.Sample
}

func newPerformanceRecorder() *performanceRecorder {
	r := &performanceRecorder{started: performanceStarted}
	for _, name := range performanceMetrics {
		r.samples = append(r.samples, metrics.Sample{Name: name})
	}
	return r
}

func (r *performanceRecorder) read(event string) performanceSample {
	now := time.Now()
	s := performanceSample{Event: event, Time: now.UTC(), PID: os.Getpid(), UptimeSeconds: now.Sub(r.started).Seconds(), Go: make(map[string]any, len(r.samples))}
	metrics.Read(r.samples)
	for _, sample := range r.samples {
		switch sample.Value.Kind() {
		case metrics.KindUint64:
			s.Go[sample.Name] = sample.Value.Uint64()
		case metrics.KindFloat64:
			s.Go[sample.Name] = sample.Value.Float64()
		}
	}
	var err error
	s.Process, err = readProcessUsage()
	if err != nil {
		s.ProcessError = err.Error()
	}
	if !r.previous.IsZero() && s.Process.Supported {
		s.Process.CPUPercent = max(0, (s.Process.CPUSeconds-r.previousCPU)/now.Sub(r.previous).Seconds()*100)
	}
	r.previous, r.previousCPU = now, s.Process.CPUSeconds
	return s
}

func writePerformance(value any) {
	data, err := json.Marshal(value)
	if err != nil {
		Printf(Performance, "", "performance encoding failed: %v", err)
		return
	}
	Printf(Performance, "", "performance %s", data)
}

// StartPerformance records startup, periodic samples and graceful shutdown in
// the existing bounded runtime log. It never forces GC or writes heap dumps.
// Stop it before the core closes its store; keep runtime logging open until
// core shutdown finishes so final persistence errors can still be recorded.
func StartPerformance() func() {
	r := newPerformanceRecorder()
	build := map[string]any{"event": "performance_start", "pid": os.Getpid(), "time": time.Now().UTC(), "version": appinfo.Version, "go_version": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH, "logical_cpus": runtime.NumCPU()}
	if info, ok := debug.ReadBuildInfo(); ok {
		build["module_version"] = info.Main.Version
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" || setting.Key == "vcs.modified" {
				build[setting.Key] = setting.Value
			}
		}
	}
	writePerformance(build)
	writePerformance(r.read("startup"))
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(performanceInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				writePerformance(r.read("sample"))
			case <-stop:
				writePerformance(r.read("shutdown"))
				return
			}
		}
	}()
	return sync.OnceFunc(func() { close(stop); <-done })
}
