package architecture

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

const mygo = "github.com/egoist/mygo"

var display = []string{
	"gcode/internal/desktop", "gcode/internal/design", "gcode/internal/designsystem", "gcode/internal/workbench",
	mygo, "github.com/go-gl", "github.com/jezek/xgb", "github.com/BurntSushi/xgb", "golang.org/x/exp/shiny",
	"golang.org/x/mobile/gl", "gioui.org", "github.com/veandco/go-sdl2", "github.com/gotk3",
	"github.com/webview", "github.com/wailsapp", "github.com/gen2brain",
}

func TestReleaseDependencies(t *testing.T) {
	type build struct{ entry, goos, arch, cgo string }
	targets := []build{
		{"cmd/gcode-server", "linux", "amd64", "0"},
		{"cmd/gcode-relay", "linux", "amd64", "0"},
		{"cmd/gcode", "windows", "amd64", "0"},
		{"cmd/gcode", "darwin", "arm64", "1"},
		{"hostkit", "android", "arm64", "1"},
		{"hostkit", "ios", "arm64", "1"},
	}
	for _, entry := range []string{"internal/agent", "internal/contracts", "internal/model", "internal/profile", "internal/projection", "internal/session/...", "internal/host"} {
		for _, system := range []string{"linux", "windows"} {
			targets = append(targets, build{entry, system, "amd64", "0"})
		}
	}
	for _, target := range targets {
		t.Run(target.entry+"/"+target.goos, func(t *testing.T) {
			env := append(os.Environ(), "GOFLAGS=", "GOOS="+target.goos, "GOARCH="+target.arch, "CGO_ENABLED="+target.cgo)
			run := func(args ...string) string {
				t.Helper()
				cmd := exec.CommandContext(t.Context(), "go", args...)
				cmd.Dir = "../.."
				cmd.Env = env
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("go %v: %v\n%s", args, err, out)
				}
				return string(out)
			}
			if target.goos == "linux" && strings.HasPrefix(target.entry, "cmd/") {
				run("build", "-trimpath", "-o", t.TempDir(), "./"+target.entry)
			}
			for _, dep := range strings.Fields(run("list", "-deps", "./"+target.entry)) {
				if forbidden(target.entry, dep) {
					t.Errorf("%s depends on %s", target.entry, dep)
				}
			}
		})
	}
}

func forbidden(entry, dep string) bool {
	uses := func(packages ...string) bool {
		for _, p := range packages {
			if dep == p || strings.HasPrefix(dep, p+"/") {
				return true
			}
		}
		return false
	}
	if uses("gcode/internal/e2e", "gcode/internal/testenv", mygo+"/plugins/automation") {
		return true
	}
	if strings.HasPrefix(entry, "internal/") {
		if uses("gcode/cmd", "gcode/hostkit", "gcode/internal/remote", "gcode/internal/relay", "gcode/internal/relaydial", "gcode/internal/hostrelay") {
			return true
		}
		if entry != "internal/host" && uses("gcode/internal/host") {
			return true
		}
		if entry != "internal/host" && entry != "internal/projection" && uses("gcode/internal/projection") {
			return true
		}
	}
	switch entry {
	case "cmd/gcode":
		return uses("gcode/hostkit")
	case "hostkit":
		if uses(mygo) {
			return true
		}
		if dep == "gcode/internal/session/tree" {
			return false
		}
		return uses("gcode/internal/agent", "gcode/internal/host", "gcode/internal/modelcatalog",
			"gcode/internal/session", "gcode/internal/terminalhost", "gcode/internal/desktop",
			"gcode/internal/workbench", "gcode/internal/gitworkspace", "gcode/internal/workspace")
	case "cmd/gcode-relay":
		if uses("gcode/internal/agent", "gcode/internal/host", "gcode/internal/session", "gcode/internal/remote", "gcode/internal/contracts", "gcode/internal/model") {
			return true
		}
	case "internal/agent", "internal/contracts", "internal/model", "internal/projection":
		if uses("gcode/internal/storage", "gcode/internal/applog", "gcode/internal/modelcatalog",
			"gcode/internal/profile", "gcode/internal/providers", "gcode/internal/session", "gcode/internal/workspace") {
			return true
		}
		if entry != "internal/agent" && uses("gcode/internal/agent") {
			return true
		}
	}
	if dep == mygo+"/netproxy" {
		return false
	}
	for _, fragment := range []string{"webview", "glfw", "opengl", "gtk", "wayland", "cairo"} {
		if strings.Contains(strings.ToLower(dep), fragment) {
			return true
		}
	}
	return uses(display...)
}

func TestCoreDependencyDirections(t *testing.T) {
	for _, tc := range []struct {
		entry, dep string
		blocked    bool
	}{
		{"internal/host", "gcode/internal/remote/wire", true},
		{"internal/host", "gcode/internal/projection", false},
		{"internal/session/...", "gcode/internal/desktop", true},
		{"internal/session/...", "gcode/internal/host", true},
		{"internal/contracts", "gcode/internal/profile", true},
		{"internal/contracts", "gcode/internal/projection", true},
		{"internal/projection", "gcode/internal/contracts", false},
		{"internal/projection", "gcode/internal/remote", true},
		{"internal/agent", "gcode/internal/model", false},
		{"internal/model", "gcode/internal/agent", true},
	} {
		if forbidden(tc.entry, tc.dep) != tc.blocked {
			t.Errorf("%s -> %s: expected forbidden=%t", tc.entry, tc.dep, tc.blocked)
		}
	}
}
