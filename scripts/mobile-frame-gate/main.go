// Command mobile-frame-gate measures one frame-gate scene of the phone client on
// a device: it installs the APK, opens the scene through the app's own
// gcode://framegate link, and grades the display's frame timings from the
// platform's frame statistics.
//
// The Go side of the gate (the client's own work per frame) is printed by the app
// into the system log during the same run; this command collects both numbers and
// fails unless both hold. A desktop, an emulator or a golden image is not evidence
// for the display half (docs/requirements-host-mobile.md §7).
//
//	go run ./scripts/mobile-frame-gate -apk build/mobile/android/gcode-0.0.8-arm64.apk
package main

import (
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
)

// report is the evidence one run writes. It keeps the two halves apart: what the
// Go side spent per frame, and what the display spent per frame.
type report struct {
	Package     string                   `json:"package"`
	Serial      string                   `json:"serial,omitempty"`
	Scene       string                   `json:"scene"`
	Seconds     int                      `json:"seconds"`
	RefreshHz   float64                  `json:"refreshHz"`
	GoSide      goSide                   `json:"goSide"`
	Display     mobilegate.DisplayReport `json:"display"`
	WithinGate  bool                     `json:"withinGate"`
	Unverified  []string                 `json:"unverified,omitempty"`
	CollectedAt time.Time                `json:"collectedAt"`
}

// goSide is what the app logged about its own frame work.
type goSide struct {
	Frames  int    `json:"frames"`
	P50     string `json:"p50"`
	P99     string `json:"p99"`
	Budget  string `json:"budget"`
	Verdict string `json:"verdict"`
}

func main() {
	apk := flag.String("apk", "", "APK to install (required unless -skip-install)")
	pkg := flag.String("package", "dev.gcode.mobile", "Android package name")
	serial := flag.String("serial", "", "adb device serial (default: the only connected device)")
	seconds := flag.Int("seconds", 20, "How long the scene runs before the frame timings are read")
	hz := flag.Float64("hz", mobilegate.RefreshHz, "The display's refresh rate")
	skipInstall := flag.Bool("skip-install", false, "Use the version already installed")
	out := flag.String("out", "", "Write the report here as JSON")
	flag.Parse()
	if flag.NArg() != 0 {
		fail("mobile-frame-gate accepts flags only")
	}
	if *apk == "" && !*skipInstall {
		built, err := newestAPK(filepath.Join("build", "mobile"))
		if err != nil {
			fail("%v", err)
		}
		*apk = built
	}
	if *seconds < 16 {
		fail("-seconds must be at least 16: the app's gate scene runs for 15 seconds")
	}

	if *apk != "" && !*skipInstall {
		if _, err := run(adb(*serial, "install", "-r", *apk)...); err != nil {
			fail("install %s: %v", *apk, err)
		}
	}
	if _, err := run(adb(*serial, "shell", "dumpsys", "gfxinfo", *pkg, "reset")...); err != nil {
		fail("reset frame statistics: %v", err)
	}
	if _, err := run(adb(*serial, "logcat", "-c")...); err != nil {
		fail("clear the log: %v", err)
	}
	if _, err := run(adb(*serial, "shell", "am", "start", "-W", "-a", "android.intent.action.VIEW", "-d", "gcode://framegate", *pkg)...); err != nil {
		fail("start the frame gate scene: %v", err)
	}
	// The scene runs for its own fixed duration; wait for it to finish so the
	// statistics cover the whole run.
	time.Sleep(time.Duration(*seconds) * time.Second)

	dump, err := run(adb(*serial, "shell", "dumpsys", "gfxinfo", *pkg, "framestats")...)
	if err != nil {
		fail("read frame statistics: %v", err)
	}
	frames, err := mobilegate.ParseFrameStats(dump)
	if err != nil {
		fail("%v: the app must be on screen with the scene running", err)
	}
	logText, _ := run(adb(*serial, "logcat", "-d")...)
	goReport := parseGoSide(logText)

	result := report{
		Package:     *pkg,
		Serial:      *serial,
		Scene:       "framegate",
		Seconds:     *seconds,
		RefreshHz:   *hz,
		GoSide:      goReport,
		Display:     mobilegate.GradeFrameTimes(frames),
		CollectedAt: time.Now().UTC(),
	}
	result.WithinGate = result.Display.WithinGate && goReport.Verdict == "pass"
	if goReport.Verdict == "" {
		result.Unverified = append(result.Unverified, "the app logged no Go-side frame report, so only the display half was graded")
	}
	if *hz != mobilegate.RefreshHz {
		result.Unverified = append(result.Unverified, fmt.Sprintf("the gate is defined at %d Hz; this run reports %g Hz and its budget was not adjusted", mobilegate.RefreshHz, *hz))
	}

	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		fail("%v", err)
	}
	fmt.Println(string(encoded))
	if *out != "" {
		if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
			fail("%v", err)
		}
		if err := os.WriteFile(*out, append(encoded, '\n'), 0o644); err != nil {
			fail("%v", err)
		}
	}
	if !result.WithinGate {
		os.Exit(1)
	}
}

// goReportPattern reads the line the app logs when a gate run finishes.
var goReportPattern = regexp.MustCompile(`frame gate: frames=(\d+) p50=(\S+) p99=(\S+) budget=(\S+) verdict=(\w+)`)

func parseGoSide(logText string) goSide {
	matches := goReportPattern.FindAllStringSubmatch(logText, -1)
	if len(matches) == 0 {
		return goSide{}
	}
	// The last run on the log is the one that belongs to this scene.
	last := matches[len(matches)-1]
	frames, _ := strconv.Atoi(last[1])
	return goSide{Frames: frames, P50: last[2], P99: last[3], Budget: last[4], Verdict: last[5]}
}

func adb(serial string, args ...string) []string {
	command := []string{"adb"}
	if serial != "" {
		command = append(command, "-s", serial)
	}
	return append(command, args...)
}

func run(command ...string) (string, error) {
	if len(command) == 0 {
		return "", errors.New("empty command")
	}
	cmd := exec.Command(command[0], command[1:]...)
	out, err := cmd.CombinedOutput()
	text := string(out)
	if err != nil {
		return text, fmt.Errorf("%s: %w\n%s", strings.Join(command, " "), err, text)
	}
	return text, nil
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

// newestAPK finds the built APK under out/, so the command works right after
// `go tool mygo build -platform android ./mobile` without a path.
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
		return "", fmt.Errorf("no APK under %s: build one with go tool mygo build -platform android ./mobile", root)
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
