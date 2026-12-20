// Command mobile-frame-gate measures one frame-gate scene of the phone client on
// a device: it checks that the device's numbers may count as evidence at all, then
// installs the APK, opens the scene through the app's own gcode-framegate://run link,
// and grades the display's frame timings from the platform's frame statistics.
//
// The Go side of the gate (the client's own work per frame) is printed by the app
// into the system log during the same run; this command collects both numbers and
// passes only when both hold. A desktop, an emulator or a golden image is not
// evidence for either half (docs/requirements-host-mobile.md §7).
//
//	go run ./scripts/mobile-frame-gate -apk build/framegate/android/gcode-framegate-1.0.0.apk
//	go run ./scripts/mobile-frame-gate -evidence output/frame-gate.json
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"gcode/internal/mobilegate"
	"gcode/scripts/frameprovenance"
)

// reportVersion names the shape of the evidence file. It changes whenever a
// reader would have to change: a report is evidence, not a scratch file.
const reportVersion = 3

// Report is what one run writes, and what -evidence re-grades. The two halves of
// the gate stay apart: what the Go side spent per frame, and what the display
// spent per frame, each with the device those numbers came from.
type Report struct {
	Version    int                      `json:"version"`
	Package    string                   `json:"package"`
	Scene      string                   `json:"scene"`
	Seconds    int                      `json:"seconds"`
	Device     frameprovenance.Device   `json:"device"`
	Admissible bool                     `json:"admissible"`
	Refusals   []string                 `json:"refusals,omitempty"`
	GoSide     GoSide                   `json:"goSide"`
	Display    mobilegate.DisplayReport `json:"display"`
	// FrameNanos is every graded frame's duration, so a reviewer re-grades the
	// numbers instead of trusting the verdict written beside them.
	FrameNanos  []int64         `json:"frameNanos,omitempty"`
	Surface     *SurfaceCapture `json:"surface,omitempty"`
	APKSHA256   string          `json:"apkSha256,omitempty"`
	WithinGate  bool            `json:"withinGate"`
	Unverified  []string        `json:"unverified,omitempty"`
	CollectedAt time.Time       `json:"collectedAt"`
}

// GoSide is what the app logged about its own frame work.
type GoSide struct {
	Frames  int    `json:"frames"`
	P50     string `json:"p50"`
	P99     string `json:"p99"`
	Budget  string `json:"budget"`
	Verdict string `json:"verdict"`
}

func main() {
	apk := flag.String("apk", "", "APK to install (default: the newest under build/framegate)")
	const pkg = "dev.gcode.framegate"
	serial := flag.String("serial", "", "adb device serial (default: the only connected device)")
	seconds := flag.Int("seconds", 20, "Seconds to sample SurfaceFlinger after launching the scene")
	hz := flag.Float64("hz", 0, "The display's refresh rate; 0 reads it from the device")
	skipInstall := flag.Bool("skip-install", false, "Use the version already installed")
	out := flag.String("out", "", "Write the report here as JSON")
	evidence := flag.String("evidence", "", "Re-grade a written report instead of measuring")
	flag.Parse()
	if flag.NArg() != 0 {
		fail("mobile-frame-gate accepts flags only")
	}
	if *evidence != "" {
		regrade(*evidence)
		return
	}
	if *seconds < 16 {
		fail("-seconds must be at least 16: the app's gate scene runs for 15 seconds")
	}

	device, source := deviceProvenance(*serial, *hz)
	device.RefreshSource = source
	result := Report{
		Version:     reportVersion,
		Package:     pkg,
		Scene:       "framegate",
		Seconds:     *seconds,
		Device:      device,
		Admissible:  true,
		CollectedAt: time.Now().UTC(),
	}
	if refusals := frameprovenance.Refusals(device, device.RefreshHz, source); len(refusals) > 0 {
		// Numbers from this device may not be graded, so nothing is measured: a
		// report that says "unverified" is worth more than a passing number that
		// came from an emulator.
		result.Admissible = false
		result.Refusals = refusals
		write(&result, *out)
		fmt.Fprintf(os.Stderr, "this device's frames are not evidence:\n  %s\n", strings.Join(refusals, "\n  "))
		// 2, not 1: "not evidence" is a different answer from "measured and failed".
		os.Exit(2)
	}

	if *apk == "" && !*skipInstall {
		built, err := newestAPK(filepath.Join("build", "framegate"))
		if err != nil {
			fail("%v", err)
		}
		*apk = built
	}
	if *apk != "" && !*skipInstall {
		if _, err := run(adb(device.Serial, "install", "-r", *apk)...); err != nil {
			fail("install %s: %v", *apk, err)
		}
	}
	digest, err := installedAPKDigest(device.Serial, pkg, *apk)
	if err != nil {
		fail("verify installed APK: %v", err)
	}
	result.APKSHA256 = digest
	// The log is read from this moment on instead of being cleared: the device is
	// shared with whoever else is using it, and their session is not this gate's
	// to throw away.
	startedEpoch, err := run(adb(device.Serial, "shell", "date", "+%s.%N")...)
	if err != nil {
		fail("read the device clock: %v", err)
	}
	startedAt := strings.TrimSpace(startedEpoch)
	if !epochTimestamp.MatchString(startedAt) {
		fail("the device did not return an epoch timestamp with fractional seconds")
	}
	baseline, err := surfaceBaseline(device.Serial, pkg)
	if err != nil {
		fail("read the pre-run SurfaceFlinger state: %v", err)
	}

	// Waiting for a draw here would delay the first ring sample on cold starts.
	startOutput, err := run(adb(device.Serial, "shell", "am", "start", "-S", "-a", "android.intent.action.VIEW", "-d", "gcode-framegate://run", pkg)...)
	if err != nil {
		fail("start the frame gate scene: %v", err)
	}
	// `am start` exits 0 even when it resolves nothing, so the output is what says
	// whether the scene is on screen.
	if reason := amStartFailed(startOutput); reason != "" {
		fail("the frame gate scene did not start (%s). Is %s installed with its gcode-framegate:// link?", reason, pkg)
	}
	capture, frames := collectSurface(device.Serial, pkg, time.Duration(*seconds)*time.Second, baseline)
	logText, err := run(adb(device.Serial, "logcat", "-d", "-T", startedAt, "-s", "mygo:I")...)
	if err != nil {
		capture.Issues = append(capture.Issues, "could not read the Go-side Android log for this run")
	}
	result.Surface, result.FrameNanos = &capture, frames
	result.GoSide = parseGoSide(logText)
	grade(&result)
	write(&result, *out)
	if !result.WithinGate {
		os.Exit(1)
	}
}

// decide grades the two halves at the device's own refresh rate and refuses to
// call anything a pass while a question about the measurement is open: an
// "unverified" note and a "withinGate" true in one report is a report a reader
// will misread.
//
// The Go side is graded from its numbers, not from the verdict the app printed:
// the app measures at the rate it assumed (60 Hz), and a 120 Hz device must hold
// the Go side to half of that.
func decide(r *Report) {
	r.Unverified = nil
	if r.Surface != nil {
		r.Unverified = append(r.Unverified, r.Surface.Issues...)
	}
	hz := r.Device.RefreshHz
	if r.Surface != nil && len(r.Surface.RefreshPeriodsNanos) == 1 && hz > 0 {
		period := r.Surface.RefreshPeriodsNanos[0]
		expected := float64(time.Second) / hz
		if float64(period) < expected*0.99 || float64(period) > expected*1.01 {
			r.Unverified = append(r.Unverified, fmt.Sprintf(
				"the SurfaceFlinger period %s disagrees with the selected %g Hz", time.Duration(period), hz))
		}
	}
	if r.Display.Frames < mobilegate.MinFrames {
		r.Unverified = append(r.Unverified, fmt.Sprintf(
			"the scene produced %d frames, fewer than the %d a run needs: it did not run, or it was interrupted",
			r.Display.Frames, mobilegate.MinFrames))
	}
	if r.GoSide.Verdict == "" {
		r.Unverified = append(r.Unverified, "the app logged no Go-side frame report, so only the display half was graded")
	} else {
		budget := mobilegate.WorkBudgetAt(hz)
		if r.GoSide.Frames < mobilegate.MinFrames {
			r.Unverified = append(r.Unverified, fmt.Sprintf(
				"the app measured %d of its own frames, fewer than the %d a run needs",
				r.GoSide.Frames, mobilegate.MinFrames))
		}
		p99, err := time.ParseDuration(r.GoSide.P99)
		if err != nil {
			r.Unverified = append(r.Unverified, fmt.Sprintf("the Go side's p99 %q is not a duration", r.GoSide.P99))
		} else if p99 > budget {
			r.Unverified = append(r.Unverified, fmt.Sprintf(
				"the Go side's p99 %s is over the %s budget at %g Hz", p99, budget, hz))
		}
	}
	r.WithinGate = r.Admissible && len(r.Unverified) == 0 && r.Display.WithinGate
}

func grade(r *Report) {
	frames := make([]time.Duration, len(r.FrameNanos))
	for i, nanos := range r.FrameNanos {
		frames[i] = time.Duration(nanos)
	}
	r.Display = mobilegate.GradeFrameTimesAt(frames, r.Device.RefreshHz)
	decide(r)
}

// regrade re-grades a written report from its frame numbers. The verdict in the
// file is never trusted: a number written once must still be able to argue for
// itself.
func regrade(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		fail("%v", err)
	}
	var r Report
	if err := json.Unmarshal(data, &r); err != nil {
		fail("%s: %v", path, err)
	}
	if len(r.FrameNanos) == 0 {
		fail("%s: the report carries no frame numbers, so it cannot be re-graded", path)
	}
	if r.Device.RefreshHz <= 0 {
		fail("%s: the report has no recorded device refresh rate, so it cannot be re-graded", path)
	}
	for _, nanos := range r.FrameNanos {
		if nanos <= 0 {
			fail("%s: the report contains an invalid presentation interval", path)
		}
	}
	grade(&r)
	encoded, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		fail("%v", err)
	}
	fmt.Println(string(encoded))
	if !r.WithinGate {
		os.Exit(1)
	}
}

// deviceProvenance reads what the device says about itself and where its refresh
// rate came from. It never assumes a rate: an unreadable display is a refusal.
func deviceProvenance(serial string, hz float64) (frameprovenance.Device, string) {
	if serial == "" {
		attached, err := run(adb("", "devices", "-l")...)
		if err != nil {
			fail("%v", err)
		}
		picked, err := frameprovenance.PickDevice(frameprovenance.ParseDevices(attached), "")
		if err != nil {
			fail("%v", err)
		}
		serial = picked.Serial
	}
	props, err := run(adb(serial, "shell", "getprop")...)
	if err != nil {
		fail("%v", err)
	}
	device := frameprovenance.ParseProps(props, serial)
	source := ""
	if hz > 0 {
		device.RefreshHz, source = hz, "flag -hz"
		return device, source
	}
	display, err := run(adb(serial, "shell", "dumpsys", "display")...)
	if err != nil {
		fail("%v", err)
	}
	rate, parsedSource, err := frameprovenance.ParseRefreshRate(display)
	if err != nil {
		device.RefreshHz = 0
		return device, ""
	}
	device.RefreshHz, source = rate, parsedSource
	return device, source
}

// goReportPattern reads the line the app logs when a gate run finishes.
var goReportPattern = regexp.MustCompile(`frame gate: frames=(\d+) p50=(\S+) p99=(\S+) budget=(\S+) verdict=(\w+)`)
var epochTimestamp = regexp.MustCompile(`^\d+\.\d{1,9}$`)

func parseGoSide(logText string) GoSide {
	matches := goReportPattern.FindAllStringSubmatch(logText, -1)
	if len(matches) == 0 {
		return GoSide{}
	}
	// The last run on the log is the one that belongs to this scene.
	last := matches[len(matches)-1]
	frames, _ := strconv.Atoi(last[1])
	return GoSide{Frames: frames, P50: last[2], P99: last[3], Budget: last[4], Verdict: last[5]}
}

// amStartFailed reports what `am start` printed when it started nothing, or "".
// The command's exit status is 0 either way.
func amStartFailed(output string) string {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Error:") || strings.Contains(line, "unable to resolve Intent") {
			return line
		}
	}
	return ""
}

func adb(serial string, args ...string) []string {
	command := []string{"adb"}
	if serial != "" {
		command = append(command, "-s", serial)
	}
	return append(command, args...)
}

func run(command ...string) (string, error) {
	return runContext(context.Background(), command...)
}

func runContext(ctx context.Context, command ...string) (string, error) {
	if len(command) == 0 {
		return "", errors.New("empty command")
	}
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	out, err := cmd.CombinedOutput()
	text := string(out)
	if err != nil {
		return text, fmt.Errorf("%s: %w\n%s", strings.Join(command, " "), err, text)
	}
	return text, nil
}

// write prints the report and, when asked, records it. Evidence is written before
// the exit status says whether it passed: a failed run is evidence too.
func write(report *Report, path string) {
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fail("%v", err)
	}
	fmt.Println(string(encoded))
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fail("%v", err)
	}
	if err := os.WriteFile(path, append(encoded, '\n'), 0o644); err != nil {
		fail("%v", err)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

// newestAPK finds the built APK under root, so the command works right after
// `GOFLAGS=-tags=framegate go tool mygo build -platform android/arm64 ./scripts/mobile-frame-gate` without a path.
func newestAPK(root string) (string, error) {
	var found []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !entry.IsDir() && strings.HasSuffix(path, ".apk") {
			found = append(found, path)
		}
		return nil
	})
	if err != nil || len(found) == 0 {
		return "", fmt.Errorf("no APK under %s: build one with GOFLAGS=-tags=framegate go tool mygo build -platform android/arm64 ./scripts/mobile-frame-gate", root)
	}
	sort.Slice(found, func(i, j int) bool {
		left, _ := os.Stat(found[i])
		right, _ := os.Stat(found[j])
		if left == nil || right == nil {
			return found[i] < found[j]
		}
		return left.ModTime().After(right.ModTime())
	})
	return found[0], nil
}
