package mobilegate

import (
	"testing"
	"time"
)

func TestStatsPercentileAndVerdict(t *testing.T) {
	stats := NewStats("test")
	if stats.Count() != 0 || stats.Percentile(0.5) != 0 {
		t.Fatal("an empty run must report no percentile, not a fast one")
	}
	if ok, _ := stats.Verdict(); ok {
		t.Fatal("an empty run must not pass the gate")
	}
	for i := 1; i <= 100; i++ {
		stats.Observe(time.Duration(i) * time.Microsecond)
	}
	if got := stats.Percentile(0); got != time.Microsecond {
		t.Fatalf("p0 = %v", got)
	}
	if got := stats.Percentile(0.5); got != 50*time.Microsecond {
		t.Fatalf("p50 = %v", got)
	}
	if got := stats.Percentile(1); got != 100*time.Microsecond {
		t.Fatalf("p100 = %v", got)
	}
	stats.Reset()
	if stats.Count() != 0 {
		t.Fatal("Reset must drop the previous run")
	}
	const limit = time.Second / 60 / 4
	for i := 0; i < 100; i++ {
		stats.Observe(limit)
	}
	if ok, worst := stats.Verdict(); !ok || worst != limit {
		t.Fatalf("verdict=%v worst=%v", ok, worst)
	}
}

func TestStatsVerdictGradesTheTail(t *testing.T) {
	stats := NewStats("test")
	for i := 0; i < 98; i++ {
		stats.Observe(time.Millisecond)
	}
	// Only the p99 crosses the 60 Hz work budget. The mean stays below it.
	for range 2 {
		stats.Observe(time.Second/60/4 + time.Nanosecond)
	}
	if ok, _ := stats.Verdict(); ok {
		t.Fatal("a p99 over the work budget must fail")
	}
}

func TestGradeFrameTimesFailsOnTheTail(t *testing.T) {
	var frames []time.Duration
	for i := 0; i < 98; i++ {
		frames = append(frames, 16*time.Millisecond)
	}
	frames = append(frames, 40*time.Millisecond, 40*time.Millisecond)
	report := GradeFrameTimes(frames)
	if report.WithinGate {
		t.Fatalf("a stuttering tail must fail: %+v", report)
	}
	if report.Jank != 2 || report.Max != 40*time.Millisecond {
		t.Fatalf("report = %+v", report)
	}

	// The fixed direction is zero dropped frames: one late frame fails the gate,
	// however good the mean is.
	steady := make([]time.Duration, 0, 100)
	for i := 0; i < 99; i++ {
		steady = append(steady, 16*time.Millisecond)
	}
	one := GradeFrameTimes(append(append([]time.Duration(nil), steady...), 40*time.Millisecond))
	if one.WithinGate || one.Jank != 1 {
		t.Fatalf("one late frame must fail: %+v", one)
	}
	steady = append(steady, 16*time.Millisecond)
	if report := GradeFrameTimes(steady); !report.WithinGate || report.Budget != time.Second/60 {
		t.Fatalf("a steady 60 Hz scene must pass: %+v", report)
	}
	if report := GradeFrameTimes(nil); report.WithinGate {
		t.Fatal("an empty scene must not pass")
	}
}
