//go:build ignore

// Check-server-deps guards the dependency boundary of the headless service
// entries. Both of them — the authenticated host and the public relay — must
// cross-compile to a static Linux binary with cgo off, and neither dependency
// graph may reach the desktop UI, MyGo UI, or any native window/webview/GL stack:
// they run with no display server and no MyGo. Run it from anywhere inside the
// checkout:
//
//	go run scripts/check-server-deps.go
//
// Exit code 0 means both builds succeeded and both boundaries held. Exit code 1
// means a build failure or a boundary violation; every offending package is
// printed with the reason it is rejected.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// headlessEntry is one service process that must build statically and stay
// outside the display stack: the authenticated host and the public relay.
type headlessEntry struct {
	name        string
	packagePath string
}

func headlessEntries() []headlessEntry {
	return []headlessEntry{
		{name: "gcode-server", packagePath: "./cmd/gcode-server"},
		{name: "gcode-relay", packagePath: "./cmd/gcode-relay"},
	}
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "check-server-deps: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	root, err := repositoryRoot()
	if err != nil {
		return err
	}
	artifacts, err := os.MkdirTemp("", "gcode-server-deps-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(artifacts)
	environment := append(os.Environ(), "GOOS=linux", "CGO_ENABLED=0")
	arch, err := goEnv(root, environment, "GOARCH")
	if err != nil {
		return err
	}
	var rejected int
	for _, entry := range headlessEntries() {
		binary := filepath.Join(artifacts, entry.name)
		if err = buildEntry(root, entry, binary, environment); err != nil {
			return err
		}
		packages, err := entryPackages(root, environment, entry)
		if err != nil {
			return err
		}
		fmt.Printf("%s: build OK — CGO_ENABLED=0 GOOS=linux go build %s (%s static binary, linux/%s)\n",
			entry.name, entry.packagePath, staticSize(binary), arch)
		violations := boundaryViolations(packages)
		for _, violation := range violations {
			fmt.Printf("%s: BOUNDARY VIOLATION %s (%s)\n", entry.name, violation.packagePath, violation.reason)
		}
		fmt.Printf("%s: packages %d\n", entry.name, len(packages))
		if len(violations) > 0 {
			fmt.Printf("%s: boundary FAIL — %d package(s) outside the headless boundary\n", entry.name, len(violations))
			rejected += len(violations)
			continue
		}
		fmt.Printf("%s: boundary OK — no desktop, design, workbench, e2e, MyGo UI, webview or GL package in the graph\n", entry.name)
	}
	if rejected > 0 {
		return fmt.Errorf("%d package(s) outside the headless boundary", rejected)
	}
	fmt.Println("boundary: 边界通过 — gcode-server 与 gcode-relay 都不含 desktop / design / workbench / e2e / MyGo UI / webview / GL")
	return nil
}

// buildEntry builds one headless entry for Linux with cgo disabled. The
// artifact goes to a temporary directory so the checkout stays clean.
func buildEntry(root string, entry headlessEntry, output string, environment []string) error {
	command := goCommand(root, environment, "build", "-trimpath", "-o", output, entry.packagePath)
	if combined, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("CGO_ENABLED=0 GOOS=linux go build %s failed: %w\n%s", entry.packagePath, err, strings.TrimSpace(string(combined)))
	}
	info, err := os.Stat(output)
	if err != nil {
		return fmt.Errorf("inspect %s: %w", output, err)
	}
	if info.Size() == 0 {
		return errors.New("go build produced an empty binary")
	}
	return nil
}

// entryPackages lists every import path reachable from one entry for the Linux
// target, newest build cache state included.
func entryPackages(root string, environment []string, entry headlessEntry) ([]string, error) {
	command := goCommand(root, environment, "list", "-deps", "-f", "{{.ImportPath}}", entry.packagePath)
	output, err := command.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			return nil, fmt.Errorf("go list -deps %s failed: %w\n%s", entry.packagePath, err, strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("go list -deps %s failed: %w", entry.packagePath, err)
	}
	lines := strings.Split(string(output), "\n")
	seen := make(map[string]bool, len(lines))
	packages := make([]string, 0, len(lines))
	for _, line := range lines {
		name := strings.TrimSpace(line)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		packages = append(packages, name)
	}
	sort.Strings(packages)
	return packages, nil
}

func goEnv(root string, environment []string, name string) (string, error) {
	command := goCommand(root, environment, "env", name)
	output, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("go env %s: %w", name, err)
	}
	return strings.TrimSpace(string(output)), nil
}

func goCommand(root string, environment []string, arguments ...string) *exec.Cmd {
	command := exec.Command("go", arguments...)
	command.Dir = root
	command.Env = environment
	return command
}

// repositoryRoot walks up from the working directory to the module root, so the
// script also works from a subdirectory or from `make` invoked above it.
func repositoryRoot() (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if moduleRoot(directory) {
			return directory, nil
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", fmt.Errorf("no go.mod declaring `module gcode` above %s", directory)
		}
		directory = parent
	}
}

func moduleRoot(directory string) bool {
	data, err := os.ReadFile(filepath.Join(directory, "go.mod"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "module gcode" {
			return true
		}
	}
	return false
}

func staticSize(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return "unknown size"
	}
	return fmt.Sprintf("%.1f MiB", float64(info.Size())/(1<<20))
}

// boundaryViolation is one dependency that must not be reachable from the host
// entry, together with the reason the boundary rejects it.
type boundaryViolation struct {
	packagePath string
	reason      string
}

// boundaryRule rejects either one import path and its subpackages (path), or any
// import path containing a fragment (fragment), which also catches renamed
// forks of the same stack.
type boundaryRule struct {
	path     string
	fragment string
	reason   string
}

func (rule boundaryRule) matches(packagePath string) bool {
	if rule.path != "" {
		return packagePath == rule.path || strings.HasPrefix(packagePath, rule.path+"/")
	}
	return strings.Contains(strings.ToLower(packagePath), rule.fragment)
}

// serverBoundaryRules encodes the host boundary from AGENTS.md §3: the Linux
// service reuses the real Go core but needs no display server, no system
// webview and no MyGo UI.
func serverBoundaryRules() []boundaryRule {
	return []boundaryRule{
		{path: "gcode/internal/desktop", reason: "desktop UI belongs to cmd/gcode only"},
		{path: "gcode/internal/design", reason: "shared desktop control specs and fold thresholds are UI material"},
		{path: "gcode/internal/workbench", reason: "workbench views are desktop-only"},
		{path: "gcode/internal/e2e", reason: "the end-to-end test harness must not ship in the host binary"},
		{path: "github.com/egoist/mygo", reason: "MyGo needs a display server, a system webview and cgo"},
		{path: "github.com/go-gl", reason: "OpenGL bindings need a display and cgo"},
		{path: "github.com/jezek/xgb", reason: "X11 client needs a display server"},
		{path: "github.com/BurntSushi/xgb", reason: "X11 client needs a display server"},
		{path: "golang.org/x/exp/shiny", reason: "graphics driver needs a display"},
		{path: "golang.org/x/mobile/gl", reason: "OpenGL ES bindings need a display"},
		{path: "gioui.org", reason: "immediate-mode GUI needs a display"},
		{path: "github.com/veandco/go-sdl2", reason: "SDL windows need a display"},
		{path: "github.com/gotk3", reason: "GTK widgets need a display server"},
		{path: "github.com/webview", reason: "system webview belongs to the desktop client"},
		{path: "github.com/wailsapp", reason: "webview runtime is desktop-only"},
		{path: "github.com/gen2brain", reason: "dlopen-based webview/widget bindings need a display"},
		{fragment: "webview", reason: "webview stack needs a display server"},
		{fragment: "glfw", reason: "window/OpenGL toolkit needs a display"},
		{fragment: "opengl", reason: "OpenGL needs a display"},
		{fragment: "gtk", reason: "GTK needs a display server"},
		{fragment: "wayland", reason: "Wayland client needs a compositor"},
		{fragment: "cairo", reason: "Cairo rendering needs a graphics stack"},
	}
}

func boundaryViolations(packages []string) []boundaryViolation {
	rules := serverBoundaryRules()
	var violations []boundaryViolation
	for _, packagePath := range packages {
		for _, rule := range rules {
			// The GitHub proxy is UI-free. Its dependencies are checked separately.
			if rule.path == "github.com/egoist/mygo" && packagePath == "github.com/egoist/mygo/netproxy" {
				continue
			}
			if !rule.matches(packagePath) {
				continue
			}
			violations = append(violations, boundaryViolation{packagePath: packagePath, reason: rule.reason})
			break
		}
	}
	return violations
}
