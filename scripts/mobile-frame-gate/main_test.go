package main

import (
	"testing"
	"time"

	"gcode/internal/mobilegate"
	"gcode/scripts/frameprovenance"
)

func steadyFrames(count int) []int64 {
	frames := make([]int64, count)
	for i := range frames {
		frames[i] = int64(16 * time.Millisecond)
	}
	return frames
}

func measured(device frameprovenance.Device, frames []int64, goSide GoSide) *Report {
	report := &Report{Admissible: true, Device: device, GoSide: goSide}
	durations := make([]time.Duration, len(frames))
	for i, nanos := range frames {
		durations[i] = time.Duration(nanos)
	}
	report.Display = mobilegate.GradeFrameTimesAt(durations, device.RefreshHz)
	report.FrameNanos = frames
	return report
}

var phone = frameprovenance.Device{Serial: "MZUSYDUOMF5TDIU8", Model: "PDKM00", RefreshHz: 60, RefreshSource: "dumpsys display refreshRate"}

var passingGoSide = GoSide{Frames: 900, P50: "1ms", P99: "3ms", Budget: "4.166ms", Verdict: "pass"}

func TestDecidePassesOnlyWhenBothHalvesHold(t *testing.T) {
	cpu := passingGoSide
	cpu.Frames = 600
	report := measured(phone, steadyFrames(600), cpu)
	decide(report)
	if !report.WithinGate || len(report.Unverified) != 0 {
		t.Fatalf("a steady run with a passing Go side must pass: %+v", report)
	}
}

func TestDecideRefusesToPassWithAnOpenQuestion(t *testing.T) {
	// A slow frame is a failed display half.
	late := steadyFrames(900)
	late[500] = int64(30 * time.Millisecond)
	report := measured(phone, late, passingGoSide)
	decide(report)
	if report.WithinGate {
		t.Fatal("a dropped frame must fail the gate: the direction is zero dropped frames")
	}

	// Too few frames means the scene did not run, even when every frame was fast.
	short := measured(phone, steadyFrames(599), passingGoSide)
	decide(short)
	if short.WithinGate || len(short.Unverified) == 0 {
		t.Fatalf("a short run must stay unverified: %+v", short)
	}

	cpu := passingGoSide
	cpu.Frames = 599
	short = measured(phone, steadyFrames(600), cpu)
	decide(short)
	if short.WithinGate || len(short.Unverified) == 0 {
		t.Fatalf("a short Go sample must stay unverified: %+v", short)
	}

	// A report both "unverified" and "withinGate" is a report a reader misreads.
	noGoSide := measured(phone, steadyFrames(900), GoSide{})
	decide(noGoSide)
	if noGoSide.WithinGate || len(noGoSide.Unverified) == 0 {
		t.Fatalf("a run without the Go side must stay unverified: %+v", noGoSide)
	}

	// A refused device can never pass.
	emulator := measured(frameprovenance.Device{Serial: "emulator-5554", RefreshHz: 60, Emulator: "ro.kernel.qemu=1", RefreshSource: "dumpsys"}, steadyFrames(900), passingGoSide)
	emulator.Admissible = false
	decide(emulator)
	if emulator.WithinGate {
		t.Fatal("an inadmissible device must not pass")
	}
}

func TestDecideRejectsRefreshPeriodMismatch(t *testing.T) {
	report := measured(phone, steadyFrames(900), passingGoSide)
	report.Surface = &SurfaceCapture{RefreshPeriodsNanos: []int64{8333333}}
	decide(report)
	if report.WithinGate || len(report.Unverified) != 1 {
		t.Fatalf("expected the mismatch to invalidate the measurement: %+v", report)
	}
}

func TestDecideGradesAtTheDevicesOwnRefreshRate(t *testing.T) {
	// 16 ms frames are smooth on a 60 Hz phone and dropped frames on a 120 Hz one.
	slowFor120 := make([]int64, 900)
	for i := range slowFor120 {
		slowFor120[i] = int64(16 * time.Millisecond)
	}
	fast := phone
	fast.RefreshHz = 120
	report := measured(fast, slowFor120, passingGoSide)
	decide(report)
	if report.WithinGate {
		t.Fatalf("16 ms frames at 120 Hz must fail: %+v", report)
	}
	if report.Display.Budget >= mobilegate.FrameBudget {
		t.Fatalf("the budget did not follow the rate: %v", report.Display.Budget)
	}

	// The Go side is held to the same rate: the fixture's 3 ms p99 passes at
	// 60 Hz and fails at 120 Hz, where a frame is 8.33 ms.
	steady120 := make([]int64, 900)
	for i := range steady120 {
		steady120[i] = int64(8 * time.Millisecond)
	}
	goSideReport := measured(fast, steady120, passingGoSide)
	decide(goSideReport)
	if goSideReport.WithinGate {
		t.Fatalf("a 3 ms Go side must fail the 120 Hz work budget: %+v", goSideReport)
	}
}

func TestRegradeUsesStoredDeviceRateAndPreservesCaptureIssues(t *testing.T) {
	fast := phone
	fast.RefreshHz = 120
	r := &Report{
		Admissible: true, Device: fast, FrameNanos: steadyFrames(900),
		GoSide:  GoSide{Frames: 900, P99: "1ms", Verdict: "pass"},
		Display: mobilegate.DisplayReport{RefreshHz: 60, WithinGate: true}, WithinGate: true,
		Surface: &SurfaceCapture{Issues: []string{"frame ring has a gap"}},
	}
	grade(r)
	if r.Display.RefreshHz != 120 || r.Display.Jank != 900 || r.WithinGate || len(r.Unverified) != 1 {
		t.Fatalf("regrade trusted an old rate or dropped the collection issue: %+v", r)
	}
}

func TestAmStartFailureIsReadFromItsOutput(t *testing.T) {
	failed := "Starting: Intent { act=android.intent.action.VIEW dat=gcode-framegate://run pkg=dev.gcode.framegate }\n" +
		"Error: Activity not started, unable to resolve Intent { act=android.intent.action.VIEW dat=gcode-framegate://run pkg=dev.gcode.framegate }\n"
	if amStartFailed(failed) == "" {
		t.Fatal("am start resolves nothing but exits 0; its output must fail the run")
	}
	ok := "Starting: Intent { act=android.intent.action.VIEW dat=gcode-framegate://run pkg=dev.gcode.framegate }\nStatus: ok\nLaunchState: COLD\n"
	if reason := amStartFailed(ok); reason != "" {
		t.Fatalf("a started activity reported %q", reason)
	}
}

func TestParseGoSideTakesTheLastRun(t *testing.T) {
	log := "11-30 20:00:00.000 I/GoLog: frame gate: frames=100 p50=1ms p99=9ms budget=4.166ms verdict=fail\n" +
		"11-30 20:01:00.000 I/GoLog: frame gate: frames=900 p50=1ms p99=3ms budget=4.166ms verdict=pass\n"
	got := parseGoSide(log)
	if got.Frames != 900 || got.Verdict != "pass" {
		t.Fatalf("go side = %+v", got)
	}
	if empty := parseGoSide("nothing here"); empty.Verdict != "" {
		t.Fatalf("a log without a report must be empty, not passing: %+v", empty)
	}
}
