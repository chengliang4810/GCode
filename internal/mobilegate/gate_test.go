package mobilegate

import (
	"strings"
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
	for i := 0; i < 100; i++ {
		stats.Observe(time.Millisecond)
	}
	if ok, worst := stats.Verdict(); !ok || worst != time.Millisecond {
		t.Fatalf("verdict=%v worst=%v", ok, worst)
	}
}

func TestStatsVerdictGradesTheTail(t *testing.T) {
	stats := NewStats("test")
	for i := 0; i < 98; i++ {
		stats.Observe(time.Millisecond)
	}
	// Two frames in a hundred far slower than the budget are what a person sees
	// as a stutter, so the gate grades p99 and not the mean.
	stats.Observe(WorkBudget * 2)
	stats.Observe(WorkBudget * 2)
	if ok, _ := stats.Verdict(); ok {
		t.Fatal("a p99 over the work budget must fail")
	}
}

func TestBudgetIsAQuarterOfOneFrame(t *testing.T) {
	if FrameBudget != time.Second/60 {
		t.Fatalf("frame budget = %v", FrameBudget)
	}
	if WorkBudget != FrameBudget/4 {
		t.Fatalf("work budget = %v", WorkBudget)
	}
	if MinFrames != 600 {
		t.Fatalf("minimum frames = %v", MinFrames)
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
	if report := GradeFrameTimes(steady); !report.WithinGate {
		t.Fatalf("a steady 60 Hz scene must pass: %+v", report)
	}
	if report := GradeFrameTimes(nil); report.WithinGate {
		t.Fatal("an empty scene must not pass")
	}
}

func TestParseFrameStats(t *testing.T) {
	// Two drawn frames 16.7 ms each, one drawn frame that took 33 ms, and one row
	// the platform marks as a skipped frame, which the user never waited for.
	dump := strings.Join([]string{
		"Applications Graphics Acceleration Info:",
		"Some header the platform prints",
		"---PROFILEDATA---",
		"Flags,IntendedVsync,Vsync,OldestInputEvent,NewestInputEvent,HandleInputStart,AnimationStart,PerformTraversalsStart,DrawStart,SyncQueued,SyncStart,IssueDrawCommandsStart,SwapBuffers,FrameCompleted",
		"0,1000000,1000000,0,0,1000000,1000000,1000000,1000000,1000000,1000000,1000000,1000000,17666667",
		"0,17666667,17666667,0,0,17666667,17666667,17666667,17666667,17666667,17666667,17666667,17666667,34333334",
		"0,34333334,34333334,0,0,34333334,34333334,34333334,34333334,34333334,34333334,34333334,34333334,67666667",
		"3,67666667,67666667,0,0,67666667,67666667,67666667,67666667,67666667,67666667,67666667,67666667,84333334",
		"---PROFILEDATA---",
	}, "\n")
	frames, err := ParseFrameStats(dump)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 3 {
		t.Fatalf("frames = %d: a skipped frame must not count%v", len(frames), frames)
	}
	if frames[0] != 16666667*time.Nanosecond {
		t.Fatalf("first frame = %v", frames[0])
	}
	if frames[2] != 33333333*time.Nanosecond {
		t.Fatalf("slow frame = %v", frames[2])
	}
}

func TestParseFrameStatsWithoutData(t *testing.T) {
	if _, err := ParseFrameStats("No process found for dev.gcode.mobile"); err == nil {
		t.Fatal("a dump without timings must be an error, not an empty pass")
	}
}
