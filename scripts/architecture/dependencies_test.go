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
	for _, target := range []struct {
		entry, goos, arch, cgo string
	}{
		{"cmd/gcode-server", "linux", "amd64", "0"},
		{"cmd/gcode-relay", "linux", "amd64", "0"},
		{"cmd/gcode", "windows", "amd64", "0"},
		{"cmd/gcode", "darwin", "arm64", "1"},
		{"hostkit", "android", "arm64", "1"},
		{"hostkit", "ios", "arm64", "1"},
		{"internal/agent", "linux", "amd64", "0"},
		{"internal/agent", "windows", "amd64", "0"},
	} {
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
	case "internal/agent":
		if uses("gcode/internal/storage", "gcode/internal/applog", "gcode/internal/modelcatalog",
			"gcode/internal/host", "gcode/internal/session", "gcode/internal/remote") {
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
