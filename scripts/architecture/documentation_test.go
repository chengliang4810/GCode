package architecture

import (
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var goCommand = regexp.MustCompile("\\bgo[ \\t]+(test|vet|list|build|run)[ \\t]+([^\x60;&，。；、\\r\\n]+)")

func TestDocumentedGoTargets(t *testing.T) {
	root := os.DirFS("../..")
	docs, err := fs.Glob(root, "docs/*.md")
	if err != nil || len(docs) == 0 {
		t.Fatalf("read docs: %v", err)
	}
	seen := map[string]bool{}
	for _, name := range append(docs, "AGENTS.md", "README.md", "DESIGN.md") {
		body, err := fs.ReadFile(root, name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(body), "\n") {
			for _, target := range goTargets(line) {
				if seen[target] {
					continue
				}
				seen[target] = true
				if !hasGoSource(root, target) {
					t.Errorf("%s:%d: no Go source at %s", name, i+1, target)
				}
			}
		}
	}
	t.Logf("checked %d local Go targets", len(seen))
}

// Only read local source paths. Never run commands from documentation.
func goTargets(line string) []string {
	var targets []string
	for _, cmd := range goCommand.FindAllStringSubmatch(line, -1) {
		for args := strings.Fields(cmd[2]); len(args) > 0; args = args[1:] {
			arg := strings.Trim(args[0], "'\"")
			if arg == "-args" || arg == "|" {
				break
			}
			if (arg == "-o" || arg == "-coverprofile") && len(args) > 1 {
				args = args[1:]
				continue
			}
			if !strings.HasPrefix(arg, "./") {
				continue
			}
			targets = append(targets, arg)
			if cmd[1] == "run" {
				break
			}
		}
	}
	return targets
}

func hasGoSource(root fs.FS, target string) bool {
	if target == "./..." {
		return true
	}
	name := strings.TrimPrefix(target, "./")
	if strings.HasSuffix(name, ".go") {
		info, err := fs.Stat(root, name)
		return err == nil && info.Mode().IsRegular()
	}
	dir, recursive := strings.CutSuffix(name, "/...")
	found := false
	err := fs.WalkDir(root, dir, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name != dir && (!recursive || strings.HasPrefix(d.Name(), ".") || d.Name() == "vendor") {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(name, ".go") && !strings.HasPrefix(d.Name(), "_") && !strings.HasPrefix(d.Name(), ".") {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return err == nil && found
}

func TestGoTargetsOnlyReadsPackageArguments(t *testing.T) {
	for _, tc := range []struct {
		line string
		want []string
	}{
		{"先运行 go test ./hostkit ./cmd/gcode，覆盖终端", []string{"./hostkit", "./cmd/gcode"}},
		{"go run ./scripts/desktop-e2e -out-dir ./results", []string{"./scripts/desktop-e2e"}},
		{"go build -o ./bin/GCode ./cmd/gcode", []string{"./cmd/gcode"}},
		{"go test -race ./internal/host/... -args ./input", []string{"./internal/host/..."}},
		{"go vet ./... && go test ./internal/agent", []string{"./...", "./internal/agent"}},
	} {
		if got := goTargets(tc.line); !slices.Equal(got, tc.want) {
			t.Errorf("%q: got %v, want %v", tc.line, got, tc.want)
		}
	}
}
