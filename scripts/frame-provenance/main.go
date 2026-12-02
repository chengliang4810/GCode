// Command frame-provenance answers one question before a frame-gate run: may
// this device's numbers be graded at all?
//
// It reads the attached phone's build properties and display service, then
// either admits the device or refuses it with the reason (an emulator, a
// display below the gate's reference rate, a refresh rate nobody measured).
// It measures no frames: it decides whether a measurement would count.
//
//	go run ./scripts/frame-provenance
//	go run ./scripts/frame-provenance -serial ABC123 -json frame-device.json
//
// Exit codes: 0 the device is admissible, 2 it is not (with the reasons).
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gcode/internal/processutil"
	"gcode/scripts/frameprovenance"
)

const exitRefused = 2

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(arguments []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("frame-provenance", flag.ContinueOnError)
	flags.SetOutput(stderr)
	adbPath := flags.String("adb", "", "adb executable; defaults to `adb` on PATH, then $ANDROID_HOME/platform-tools/adb")
	serial := flags.String("serial", "", "device serial; required when more than one device is attached")
	refreshHz := flags.Float64("refresh-hz", 0, "the display's current rate, when the platform cannot report it")
	out := flags.String("json", "", "write the provenance record here")
	if err := flags.Parse(arguments); err != nil {
		return exitRefused
	}
	adb, err := findADB(*adbPath)
	if err != nil {
		fmt.Fprintf(stderr, "frame-provenance: %v\n", err)
		return exitRefused
	}
	attached, err := runADB(adb, "devices", "-l")
	if err != nil {
		fmt.Fprintf(stderr, "frame-provenance: %v\n", err)
		return exitRefused
	}
	device, err := frameprovenance.PickDevice(frameprovenance.ParseDevices(attached), *serial)
	if err != nil {
		fmt.Fprintf(stderr, "frame-provenance: %v\n", err)
		return exitRefused
	}
	props, err := runADB(adb, "-s", device.Serial, "shell", "getprop")
	if err != nil {
		fmt.Fprintf(stderr, "frame-provenance: %v\n", err)
		return exitRefused
	}
	measured := frameprovenance.ParseProps(props, device.Serial)
	measured.RefreshHz, measured.RefreshSource = refreshRate(adb, device.Serial, *refreshHz)

	record := struct {
		CollectedAt time.Time              `json:"collectedAt"`
		Tool        string                 `json:"tool"`
		Device      frameprovenance.Device `json:"device"`
		Refusals    []string               `json:"refusals,omitempty"`
		Admissible  bool                   `json:"admissible"`
	}{CollectedAt: time.Now().UTC(), Tool: "scripts/frame-provenance", Device: measured,
		Refusals: frameprovenance.Refusals(measured, measured.RefreshHz, measured.RefreshSource)}
	record.Admissible = len(record.Refusals) == 0
	if err := write(*out, record); err != nil {
		fmt.Fprintf(stderr, "frame-provenance: %v\n", err)
		return exitRefused
	}

	fmt.Fprintf(stdout, "device:   %s %s (%s), Android %s (SDK %d)\n",
		measured.Manufacturer, measured.Model, measured.Serial, measured.Android, measured.SDK)
	if measured.RefreshHz > 0 {
		fmt.Fprintf(stdout, "display:  %g Hz (%s)\n", measured.RefreshHz, measured.RefreshSource)
	} else {
		fmt.Fprintln(stdout, "display:  unknown")
	}
	if record.Admissible {
		fmt.Fprintln(stdout, "verdict:  admissible — this device's frame numbers may be graded")
		return 0
	}
	fmt.Fprintln(stdout, "verdict:  refused — these numbers are not phone frame evidence")
	for _, reason := range record.Refusals {
		fmt.Fprintf(stdout, "  - %s\n", reason)
	}
	return exitRefused
}

// refreshRate reads the display's rate from the platform, and falls back to the
// caller's number only when the platform reports nothing. The source is always
// recorded: a rate nobody measured is still a rate, as long as it says so.
func refreshRate(adb, serial string, configured float64) (float64, string) {
	for _, command := range [][]string{{"shell", "dumpsys", "display"}, {"shell", "dumpsys", "SurfaceFlinger"}} {
		text, err := runADB(adb, append([]string{"-s", serial}, command...)...)
		if err != nil {
			continue
		}
		if rate, source, err := frameprovenance.ParseRefreshRate(text); err == nil {
			return rate, source
		}
	}
	if configured > 0 {
		return configured, "flag"
	}
	return 0, ""
}

// write records the provenance, so a gate report can point at what was checked.
func write(path string, record any) error {
	if path == "" {
		return nil
	}
	encoded, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(encoded, '\n'), 0o644)
}

// runADB runs one adb command and returns its combined output.
func runADB(adb string, arguments ...string) (string, error) {
	command := exec.Command(adb, arguments...)
	command.Env = processutil.Environment(os.Environ())
	processutil.HideConsole(command)
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	if err := command.Run(); err != nil {
		return output.String(), fmt.Errorf("adb %s: %w\n%s", strings.Join(arguments, " "), err, strings.TrimSpace(output.String()))
	}
	return output.String(), nil
}

// findADB resolves the adb executable: the caller's path, then PATH, then the
// Android SDK's platform-tools.
func findADB(configured string) (string, error) {
	if configured != "" {
		if _, err := os.Stat(configured); err != nil {
			return "", fmt.Errorf("-adb %s: %w", configured, err)
		}
		return configured, nil
	}
	if found, err := exec.LookPath("adb"); err == nil {
		return found, nil
	}
	names := []string{"adb"}
	if filepath.Separator == '\\' {
		names = []string{"adb.exe", "adb"}
	}
	for _, root := range []string{os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT")} {
		if root == "" {
			continue
		}
		for _, name := range names {
			candidate := filepath.Join(root, "platform-tools", name)
			if _, err := os.Stat(candidate); err == nil {
				return candidate, nil
			}
		}
	}
	return "", errors.New("no adb: install the Android platform tools, or pass -adb <path>")
}
