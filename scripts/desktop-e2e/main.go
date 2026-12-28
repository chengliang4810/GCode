// Command desktop-e2e tests the desktop app in memory or in real windows.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"gcode/internal/processutil"
	"gcode/scripts/frameworkpin"
)

const (
	// defaultEvidenceDirName keeps generated evidence outside the checkout so a
	// full disk can be reclaimed by clearing the system temporary directory.
	defaultEvidenceDirName = "gcode-desktop-e2e"
	// evidenceRunsToKeep bounds how many per-run evidence directories survive.
	evidenceRunsToKeep = 3
)

// A matching name is only a candidate. Pruning also requires a completion marker.
var runDirPattern = regexp.MustCompile(`^\d{8}-\d{6}-\d+$`)

func main() {
	out := flag.String("out-dir", "", "Evidence directory; empty uses the system temporary directory")
	filter := flag.String("run", "TestDesktop", "Go test name expression")
	timeout := flag.Duration("timeout", 30*time.Minute, "Test suite timeout")
	native := flag.Bool("native", false, "Open real desktop windows for platform-specific verification")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "desktop-e2e accepts flags only")
		os.Exit(2)
	}
	if err := execute(*out, *filter, *timeout, *native); err != nil {
		fmt.Fprintln(os.Stderr, "desktop-e2e:", err)
		os.Exit(1)
	}
}

type evidence struct {
	SchemaVersion int      `json:"schemaVersion"`
	Status        string   `json:"status"`
	GOOS          string   `json:"goos"`
	GOARCH        string   `json:"goarch"`
	Renderer      string   `json:"renderer"`
	Automation    string   `json:"automation"`
	Tests         string   `json:"tests"`
	Binary        string   `json:"binary"`
	BinarySHA256  string   `json:"binarySha256,omitempty"`
	BinaryKept    bool     `json:"binaryKept"`
	PassedTests   []string `json:"passedTests"`
	BuildTags     []string `json:"buildTags"`
	TestExitCode  *int     `json:"testExitCode"`
	VisualParity  string   `json:"visualParity"`
	RealProvider  string   `json:"realProvider"`
}

func execute(out, filter string, timeout time.Duration, native bool) (resultErr error) {
	if _, err := regexp.Compile(filter); err != nil {
		return fmt.Errorf("invalid -run expression: %w", err)
	}
	if timeout <= 0 {
		return errors.New("-timeout must be positive")
	}
	if native && runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("native desktop tests require a graphical session; on Linux CI run under Xvfb")
	}
	root, err := checkoutRoot()
	if err != nil {
		return err
	}
	output, err := evidenceDirectory(root, out)
	if err != nil {
		return err
	}
	runDir, err := os.MkdirTemp(output, time.Now().Format("20060102-150405")+"-")
	if err != nil {
		return err
	}
	// The test binary is rebuilt on every run and is never evidence: keep it out
	// of the evidence directory and delete it as soon as the run finishes.
	binDir, err := os.MkdirTemp("", "gcode-e2e-")
	if err != nil {
		return err
	}
	binary := filepath.Join(binDir, binaryName(runtime.GOOS))
	report := evidence{
		SchemaVersion: 2, Status: "verification-failed", GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		Renderer: "MyGo native window", Automation: "github.com/egoist/mygo/plugins/automation",
		Tests: filter, Binary: binaryName(runtime.GOOS),
		PassedTests: []string{}, BuildTags: []string{"e2e"},
		VisualParity: "not-assessed", RealProvider: "not-tested",
	}
	if !native {
		report.Renderer = "MyGo in-memory platform"
		report.BuildTags = append(report.BuildTags, "gcode_headless_e2e")
	}
	fmt.Printf("Desktop E2E (%s). Evidence: %s\n", report.Renderer, runDir)
	defer func() {
		if digest, err := fileHash(binary); err == nil {
			report.BinarySHA256 = digest
		}
		removeErr := os.RemoveAll(binDir)
		data, err := json.MarshalIndent(report, "", "  ")
		if err == nil {
			err = os.WriteFile(filepath.Join(runDir, "evidence.json"), append(data, '\n'), 0600)
		}
		if err == nil {
			err = os.WriteFile(filepath.Join(runDir, completedMarker), []byte(filepath.Base(runDir)), 0600)
		}
		if err == nil {
			if pruneErr := pruneRuns(output, evidenceRunsToKeep); pruneErr != nil {
				fmt.Fprintln(os.Stderr, "desktop-e2e: prune old evidence:", pruneErr)
			}
		}
		resultErr = errors.Join(resultErr, removeErr, err)
	}()

	lock, err := frameworkpin.VerifySource(root)
	if err != nil {
		return err
	}
	deps := exec.Command("go", "list", "-deps", "./cmd/gcode")
	processutil.HideConsole(deps)
	deps.Dir = root
	dependencies, err := deps.Output()
	if err != nil {
		return fmt.Errorf("normal desktop dependency check: %w", err)
	}
	for _, dependency := range []string{report.Automation, "github.com/egoist/mygo/internal/fake", "gcode/internal/mock"} {
		if slices.Contains(strings.Fields(string(dependencies)), dependency) {
			return fmt.Errorf("%s must be excluded from normal desktop builds", dependency)
		}
	}
	report.Status = "build-failed"
	buildLog, err := os.Create(filepath.Join(runDir, "build.log"))
	if err != nil {
		return err
	}
	tags := strings.Join(report.BuildTags, ",")
	build := exec.Command("go", "build", "-tags", tags, "-ldflags", linkerFlags(runtime.GOOS, frameworkpin.LinkerFlags(lock)), "-o", binary, "./cmd/gcode")
	processutil.HideConsole(build)
	build.Dir = root
	build.Stdout, build.Stderr = io.MultiWriter(os.Stdout, buildLog), io.MultiWriter(os.Stderr, buildLog)
	buildErr := build.Run()
	closeErr := buildLog.Close()
	if err := errors.Join(buildErr, closeErr); err != nil {
		return fmt.Errorf("build E2E desktop: %w", err)
	}
	report.Status = "test-failed"
	passed, exit, err := runTests(root, runDir, binary, filter, timeout, tags, native)
	report.PassedTests, report.TestExitCode = passed, exit
	if err != nil {
		return err
	}
	if len(passed) == 0 {
		return errors.New("no desktop tests passed; check the -run filter (skipped tests do not count)")
	}
	if os.Getenv("GCODE_E2E_DEVICE_MODEL_PROVIDER_FILE") != "" && slices.Contains(passed, "TestDesktopNativePairedDeviceSwitch") {
		report.RealProvider = "passed-two-device-task-round-trips"
	}
	report.Status = "passed"
	fmt.Printf("Desktop E2E passed (%d tests). Evidence: %s\n", len(passed), runDir)
	return nil
}

func runTests(root, runDir, binary, filter string, timeout time.Duration, tags string, native bool) ([]string, *int, error) {
	textLog, err := os.Create(filepath.Join(runDir, "tests.log"))
	if err != nil {
		return nil, nil, err
	}
	defer textLog.Close()
	jsonLog, err := os.Create(filepath.Join(runDir, "tests.jsonl"))
	if err != nil {
		return nil, nil, err
	}
	defer jsonLog.Close()
	test := exec.Command("go", "test", "-json", "-tags", tags, "./internal/e2e", "-run", filter, "-count=1", "-timeout", timeout.String())
	processutil.HideConsole(test)
	test.Dir = root
	test.Env = testEnvironment(os.Environ(), binary, runDir)
	if !native {
		test.Env = append(test.Env, "GCODE_E2E_HEADLESS=1")
	}
	test.Stderr = io.MultiWriter(os.Stderr, textLog)
	stdout, err := test.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := test.Start(); err != nil {
		return nil, nil, err
	}
	stream := io.TeeReader(stdout, jsonLog)
	passed, decodeErr := collectResults(stream, io.MultiWriter(os.Stdout, textLog))
	if decodeErr != nil {
		// Drain before Wait so malformed output cannot block the child on stdout.
		_, _ = io.Copy(io.Discard, stream)
	}
	waitErr := test.Wait()
	exit := test.ProcessState.ExitCode()
	if err := errors.Join(waitErr, decodeErr); err != nil {
		return passed, &exit, fmt.Errorf("desktop tests failed: %w", err)
	}
	return passed, &exit, nil
}

func collectResults(reader io.Reader, output io.Writer) ([]string, error) {
	passed := []string{}
	decoder := json.NewDecoder(reader)
	for {
		var event struct{ Action, Test, Output string }
		if err := decoder.Decode(&event); err != nil {
			if errors.Is(err, io.EOF) {
				slices.Sort(passed)
				return slices.Compact(passed), nil
			}
			return passed, fmt.Errorf("decode go test events: %w", err)
		}
		if _, err := io.WriteString(output, event.Output); err != nil {
			return passed, err
		}
		if event.Action == "pass" && strings.HasPrefix(event.Test, "TestDesktop") && !strings.Contains(event.Test, "/") {
			passed = append(passed, event.Test)
		}
	}
}

func binaryName(goos string) string {
	if goos == "windows" {
		return "gcode-e2e.exe"
	}
	return "gcode-e2e"
}

func linkerFlags(goos, stamp string) string {
	if goos == "windows" {
		return "-H=windowsgui " + stamp
	}
	return stamp
}

func testEnvironment(env []string, binary, artifacts string) []string {
	result := make([]string, 0, len(env)+2)
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.EqualFold(key, "GCODE_E2E_BINARY") && !strings.EqualFold(key, "GCODE_E2E_ARTIFACTS") && !strings.EqualFold(key, "GCODE_E2E_HEADLESS") {
			result = append(result, entry)
		}
	}
	return append(result, "GCODE_E2E_BINARY="+binary, "GCODE_E2E_ARTIFACTS="+artifacts)
}

func checkoutRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		fields := strings.Fields(string(data))
		if err == nil && len(fields) >= 2 && fields[0] == "module" && fields[1] == "gcode" {
			return filepath.EvalSymlinks(dir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("run from the GCode checkout")
		}
		dir = parent
	}
}

// defaultEvidenceDir returns the evidence root used when -out-dir is empty. It
// lives under the system temporary directory so the whole accumulated evidence
// set can be reclaimed at once without touching the checkout.
func defaultEvidenceDir() string {
	return filepath.Join(os.TempDir(), defaultEvidenceDirName)
}

func evidenceDirectory(root, out string) (string, error) {
	out = strings.TrimSpace(out)
	if out == "" {
		out = defaultEvidenceDir()
	} else if !filepath.IsAbs(out) {
		out = filepath.Join(root, out)
	}
	out = filepath.Clean(out)
	if !within(root, out) && !withinEvidenceRoot(out) {
		return "", errors.New("evidence directory must stay in this checkout or the default temporary evidence directory")
	}
	// Check existing ancestors before creating directories through any symlinks.
	ancestor := out
	for {
		resolved, err := filepath.EvalSymlinks(ancestor)
		if err == nil {
			rel, err := filepath.Rel(ancestor, out)
			if err != nil {
				return "", err
			}
			effective := filepath.Join(resolved, rel)
			if !within(root, effective) && !withinEvidenceRoot(effective) {
				return "", errors.New("evidence directory resolves outside this checkout")
			}
			break
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			return "", err
		}
		ancestor = parent
	}
	if err := os.MkdirAll(out, 0700); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(out)
}

// withinEvidenceRoot reports whether path stays inside the default temporary
// evidence directory, tolerating platforms where the temporary directory itself
// resolves through a symlink.
func withinEvidenceRoot(path string) bool {
	if within(defaultEvidenceDir(), path) {
		return true
	}
	if resolved, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
		return within(filepath.Join(resolved, defaultEvidenceDirName), path)
	}
	return false
}

const completedMarker = ".gcode-desktop-e2e-complete"

func completedRun(dir, name string) bool {
	path := filepath.Join(dir, name)
	entry, err := os.Lstat(path)
	if err != nil || !entry.IsDir() {
		return false
	}
	marker := filepath.Join(path, completedMarker)
	info, err := os.Lstat(marker)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(name)) {
		return false
	}
	data, err := os.ReadFile(marker)
	return err == nil && string(data) == name
}

// Only a completed run belongs to the retention set. Active runs and user
// directories can have the same timestamp pattern.
func pruneRuns(dir string, keep int) error {
	if keep < 1 {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	runs := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && runDirPattern.MatchString(entry.Name()) && completedRun(dir, entry.Name()) {
			runs = append(runs, entry.Name())
		}
	}
	if len(runs) <= keep {
		return nil
	}
	var result error
	for _, name := range runs[:len(runs)-keep] {
		if completedRun(dir, name) {
			result = errors.Join(result, os.RemoveAll(filepath.Join(dir, name)))
		}
	}
	return result
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
