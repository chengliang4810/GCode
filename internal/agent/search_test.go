package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEmbeddedSearchTools(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "中文 src")
	if err := os.MkdirAll(filepath.Join(dir, "deep"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"中文 src/deep/甲.go": "first\n--Needle\nlast\n--Needle\n", "中文 src/b.go": "other", "中文 src/note.txt": "--Needle", "outside.go": "--Needle"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "b.go"), old, old); err != nil {
		t.Fatal(err)
	}
	for pattern, want := range map[string]string{"deep/**/*.go": filepath.Join(dir, "deep"), "*/file.go": dir, "../*.go": dir, "!deep/*.txt": dir, "{deep,other}/**": dir} {
		if got := globWalkRoot(dir, pattern); got != want {
			t.Errorf("%q root=%q, want %q", pattern, got, want)
		}
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("RIPGREP_CONFIG_PATH", filepath.Join(root, "outside.go"))
	tools, tasks := NewToolSet(t.Context(), RunToolOptions{})
	defer tasks.Close()
	absolute, _ := json.Marshal(map[string]string{"pattern": filepath.Join(dir, "*.go")})
	for _, tc := range []struct{ name, raw, want string }{
		{"glob", `{"pattern":"**/*.go","path":"中文 src"}`, "deep/甲.go\nb.go"},
		{"glob", string(absolute), "b.go"},
		{"glob", `{"pattern":"deep/**/*.go","path":"中文 src"}`, "deep/甲.go"},
		{"glob", `{"pattern":"not-found/**/*.go","path":"中文 src"}`, "No matches found."},
		{"glob", `{"pattern":"*.missing"}`, "No matches found."},
		{"grep", `{"pattern":"--needle","-i":true,"type":"go","path":"中文 src"}`, "deep/甲.go"},
		{"grep", `{"pattern":"--Needle","glob":"deep/*.go","path":"中文 src","output_mode":"count"}`, "deep/甲.go:2"},
		{"grep", `{"pattern":"--Needle","path":"中文 src/deep/甲.go","output_mode":"content"}`, "deep/甲.go:2:--Needle\ndeep/甲.go:4:--Needle"},
		{"grep", `{"pattern":"last","context":1,"path":"中文 src/deep/甲.go","output_mode":"content"}`, "deep/甲.go-2---Needle\ndeep/甲.go:3:last\ndeep/甲.go-4---Needle"},
		{"grep", `{"pattern":"first.*last","path":"中文 src","multiline":true}`, "deep/甲.go"},
		{"grep", `{"pattern":"missing"}`, "No matches found."},
	} {
		tool := ownedTool(t, tools, tc.name)
		out, err := tool.Execute(t.Context(), root, json.RawMessage(tc.raw))
		got := strings.ReplaceAll(strings.TrimSpace(out.Text), filepath.ToSlash(dir)+"/", "")
		if err != nil || got != tc.want || !tool.Concurrent() {
			t.Errorf("%s %s: %q, %v; want %q", tc.name, tc.raw, got, err, tc.want)
		}
	}
	for _, name := range []string{"grep", "glob"} {
		tool := ownedTool(t, tools, name)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := tool.Execute(ctx, root, json.RawMessage(`{"pattern":"x"}`)); !errors.Is(err, context.Canceled) {
			t.Errorf("%s cancellation: %v", name, err)
		}
		if _, err := tool.Execute(t.Context(), root, json.RawMessage(`{"pattern":"["}`)); err == nil {
			t.Errorf("%s accepted malformed pattern", name)
		}
	}
}

func TestGrepPersistsTruncatedResults(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "large.txt"), []byte(strings.Repeat("needle\n", maxToolLines+1)), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "full.txt")
	tools, tasks := NewToolSet(t.Context(), RunToolOptions{OpenOutput: func(context.Context) (io.WriteCloser, string, error) {
		f, err := os.Create(path)
		return f, path, err
	}})
	defer tasks.Close()
	out, err := ownedTool(t, tools, "grep").Execute(t.Context(), root, json.RawMessage(`{"pattern":"needle","output_mode":"content"}`))
	if err != nil || out.OutputFile != path || !strings.Contains(out.Text, "[Further output omitted]") || !strings.Contains(out.Text, "large.txt:1:needle") {
		t.Fatalf("output file %q, err %v", out.OutputFile, err)
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.Count(string(data), ":needle\n") != maxToolLines+1 {
		t.Fatalf("stored %d bytes: %v", len(data), err)
	}
}
