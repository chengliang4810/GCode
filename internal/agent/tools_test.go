package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/ripgrep"
)

func TestCoreToolSchemas(t *testing.T) {
	tools, taskSet := NewToolSet(t.Context(), RunToolOptions{})
	defer taskSet.Close()
	for _, tool := range tools {
		switch tool.Definition().Name {
		case "Glob", "Grep", "ListDirectory", "find", "glob", "grep", "list_directory", "Read", "Edit", "Write", "Bash", "WebFetch", "WebSearch", "TaskOutput", "TaskStop":
			t.Fatalf("obsolete tool %q", tool.Definition().Name)
		}
	}
	for name, want := range map[string][]string{
		"read": {"path"}, "write": {"path", "content"}, "edit": {"path", "edits"}, "shell": {"command"}, "web_search": {"query"}, "web_fetch": {"url"}, "task_output": {"task_id"}, "task_stop": {"task_id"},
	} {
		def := ownedTool(t, tools, name).Definition()
		if !slices.Equal(def.Parameters["required"].([]string), want) || def.Parameters["additionalProperties"] != false || len(def.Description) > 120 {
			t.Errorf("schema for %q = %+v", name, def)
		}
	}
}

func TestCoreToolsRejectInvalidArguments(t *testing.T) {
	tools, taskSet := NewToolSet(t.Context(), RunToolOptions{})
	defer taskSet.Close()
	for name, inputs := range map[string][]string{
		"read":       {`{"file_path":"file"}`, `{"path":"file","offset":0}`, `{"path":"file","limit":0}`},
		"write":      {`{"path":"file"}`, `{"path":"file","content":null}`, `{"path":"file","content":"\u0000"}`, `{"path":"file","content":""}{}`},
		"edit":       {`{"path":"file","edits":[]}`, `{"path":"file","old_string":"a","new_string":"b"}`, `{"path":"file","edits":[{"oldText":"","newText":"test"}]}`},
		"shell":      {`{"command":"  "}`, `{"command":"echo x","timeout":0}`, `{"command":"echo x","timeout":601}`, `{"command":"echo x","sandbox":true}`},
		"web_search": {`{"query":"test","unknown":true}`},
		"web_fetch":  {`{"url":"https://example.test","unknown":true}`},
	} {
		tool := ownedTool(t, tools, name)
		for _, raw := range append(inputs, `null`, `[]`) {
			if _, err := tool.Execute(t.Context(), t.TempDir(), json.RawMessage(raw)); err == nil {
				t.Fatalf("%s accepted invalid input: %s", name, raw)
			}
		}
	}
}

func TestFileToolsCreateReadAndEdit(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "nested", "新建.txt")
	created, err := (writeTool{}).Execute(t.Context(), root, json.RawMessage(`{"path":"nested/新建.txt","content":"first\nsecond"}`))
	if err != nil {
		t.Fatal(err)
	}
	w := created.Data.(map[string]any)
	patch := w["structuredPatch"].([]map[string]any)
	if w["type"] != "create" || w["originalFile"] != nil || w["filePath"] != path || len(patch) != 1 || patch[0]["oldLines"] != 0 || patch[0]["newLines"] != 2 {
		t.Fatalf("write result: %+v", w)
	}
	read, err := executeRead(t, root, map[string]any{"path": path, "offset": 2, "limit": 1})
	if err != nil {
		t.Fatal(err)
	}
	r := read.Data.(map[string]any)["file"].(map[string]any)
	if read.Text != "second" || r["filePath"] != path || r["startLine"] != 2 || r["numLines"] != 1 || r["totalLines"] != 2 {
		t.Fatalf("read result: %+v", read)
	}
	opened, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	old, err := opened.Stat()
	if err = errors.Join(err, opened.Close()); err != nil {
		t.Fatal(err)
	}
	edit, err := (editTool{}).Execute(t.Context(), root, json.RawMessage(`{"path":"nested/新建.txt","edits":[{"oldText":"second","newText":"third\nfourth"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	e := edit.Data.(map[string]any)
	patch = e["structuredPatch"].([]map[string]any)
	if e["type"] != "update" || e["filePath"] != path || e["content"] != "first\nthird\nfourth" || e["originalFile"] != "first\nsecond" || len(patch) != 1 || patch[0]["oldStart"] != 2 || patch[0]["newStart"] != 2 || !slices.Equal(patch[0]["lines"].([]string), []string{"-second", "+third", "+fourth"}) {
		t.Fatalf("edit result: %+v", e)
	}
	now, err := os.Stat(path)
	if err != nil || os.SameFile(old, now) || old.Mode() != now.Mode() {
		t.Fatalf("atomic replacement: %v -> %v (%v)", old, now, err)
	}
	updated, err := (writeTool{}).Execute(t.Context(), root, json.RawMessage(`{"path":"nested/新建.txt","content":""}`))
	if err != nil || updated.Data.(map[string]any)["type"] != "update" {
		t.Fatalf("write: %+v %v", updated, err)
	}
	if data, err := os.ReadFile(path); err != nil || len(data) != 0 {
		t.Fatalf("empty file=%q %v", data, err)
	}
}

func TestFileWriteToolsStayInsideWorkingDirectory(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	target := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(target, []byte("safe"), 0600); err != nil {
		t.Fatal(err)
	}
	paths := []string{target, filepath.Join("..", filepath.Base(outside), "secret.txt"), "."}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err == nil {
		paths = append(paths, "link/secret.txt")
	} else if runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	if err := os.Link(target, filepath.Join(root, "hardlink")); err != nil {
		t.Fatal(err)
	}
	paths = append(paths, "hardlink")
	for _, path := range paths {
		for _, tool := range []Tool{writeTool{}, editTool{}} {
			args := map[string]any{"path": path}
			if tool.Definition().Name == "write" {
				args["content"] = "changed"
			} else {
				args["edits"] = []map[string]string{{"oldText": "safe", "newText": "changed"}}
			}
			raw, _ := json.Marshal(args)
			if _, err := tool.Execute(t.Context(), root, raw); err == nil {
				t.Fatalf("%s accepted %q", tool.Definition().Name, path)
			}
		}
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "safe" {
		t.Fatalf("outside: %q %v", data, err)
	}
	if _, err := (writeTool{}).Execute(t.Context(), "", json.RawMessage(`{"path":"file","content":"x"}`)); err == nil {
		t.Fatal("missing working directory")
	}
}

func TestEditBatchMatchingPreservesUntouchedContent(t *testing.T) {
	for _, test := range []struct{ name, before, edits, want string }{
		{"reverse order BOM and CRLF", "\ufeff前言\r\n旧内容\r\n结尾\r\n", `[{"oldText":"结尾","newText":"尾声"},{"oldText":"旧内容\n","newText":"新内容\n新增\n"}]`, "\ufeff前言\r\n新内容\r\n新增\r\n尾声\r\n"},
		{"same line", "one two three", `[{"oldText":"three","newText":"1"},{"oldText":"one","newText":"three"}]`, "three two 1"},
		{"mixed line endings", "first\nold\r\nend\n", `[{"oldText":"old","newText":"new\nextra"}]`, "first\nnew\r\nextra\r\nend\n"},
		{"classic Mac", "first\rold\rend", `[{"oldText":"old","newText":"new\nextra"}]`, "first\rnew\rextra\rend"},
		{"CR LF seam", "a\rb\nc", `[{"oldText":"b","newText":""}]`, "a\r\n\nc"},
		{"fuzzy delimiters", "“保留”  \r\n“初版”—一\u00a0二   \r\n末尾\t\r\n", `[{"oldText":"\"初版\"-一 二\n","newText":"次版\n"}]`, "“保留”  \r\n次版\r\n末尾\t\r\n"},
		{"fullwidth and accent", "ＡＢＣ：Cafe\u0301\nkeep ‘curly’\n", `[{"oldText":"ABC:Café","newText":"done"}]`, "done\nkeep ‘curly’\n"},
		{"mixed exact and fuzzy", "first\n“two”\nuntouched  \n", `[{"oldText":"first","newText":"one"},{"oldText":"\"two\"","newText":"second"}]`, "one\nsecond\nuntouched  \n"},
		{"untouched Unicode and spaces", "\ufeffＡ old  \r\nＢ “word”  \r\n", `[{"oldText":"old","newText":"new"},{"oldText":"\"word\"","newText":"ok"}]`, "\ufeffＡ new  \r\nＢ ok  \r\n"},
		{"reverse mixed same line", "Ａ old “word”　\n", `[{"oldText":"\"word\"","newText":"ok"},{"oldText":"old","newText":"new"}]`, "Ａ new ok　\n"},
		{"preserve compatibility character", "ﬁ “x” \t\n", `[{"oldText":"\"x\"","newText":"y"}]`, "ﬁ y \t\n"},
		{"fuzzy same line", "“first” plus ‘second’", `[{"oldText":"\"first\"","newText":"one"},{"oldText":"'second'","newText":"two"}]`, "one plus two"},
		{"inserted text ignored", "old\nlast", `[{"oldText":"old","newText":"last"},{"oldText":"last","newText":"tail"}]`, "last\ntail"},
		{"delete final block", "first\nsecond\n", `[{"oldText":"second\n","newText":""}]`, "first\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "file")
			if err := os.WriteFile(path, []byte(test.before), 0600); err != nil {
				t.Fatal(err)
			}
			out, err := (editTool{}).Execute(t.Context(), root, json.RawMessage(`{"path":"file","edits":`+test.edits+`}`))
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != test.want || len(out.Data.(map[string]any)["structuredPatch"].([]map[string]any)) == 0 {
				t.Fatalf("got %q, want %q: %v, output=%+v", got, test.want, err, out.Data)
			}
		})
	}
}

func TestEditRejectsWholeBatchOnError(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "file")
	const source = "alpha\nrepeat repeat\n“smart”\n\"smart\"\nfinish"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	for _, edits := range []string{
		`[{"oldText":"alpha","newText":"changed"},{"oldText":"stale","newText":"bad"}]`,
		`[{"oldText":"alp","newText":"a"},{"oldText":"pha","newText":"b"}]`,
		`[{"oldText":"repeat","newText":"changed"}]`,
		`[{"oldText":"\"smart\"","newText":"changed"}]`,
		`[{"oldText":"finish","newText":"finish"}]`,
		`[{"oldText":"finish","newText":"\u0000"}]`,
		`[{"oldText":"finish"}]`,
	} {
		_, err := (editTool{}).Execute(t.Context(), root, json.RawMessage(`{"path":"file","edits":`+edits+`}`))
		if err == nil {
			t.Fatalf("accepted %s", edits)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != source {
			t.Fatalf("invalid edit changed file: %q %v", data, err)
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 {
		t.Fatalf("staging files=%v, err=%v", entries, err)
	}
}

func TestEditSerializesCompetingSessions(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "code")
	if err := os.WriteFile(path, []byte("initial"), 0600); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 8)
	var wg sync.WaitGroup
	for i := range cap(results) {
		wg.Go(func() {
			raw := fmt.Sprintf(`{"path":"code","edits":[{"oldText":"initial","newText":"result-%d"}]}`, i)
			_, err := (editTool{}).Execute(t.Context(), root, json.RawMessage(raw))
			results <- err
		})
	}
	wg.Wait()
	close(results)
	succeeded := 0
	for err := range results {
		if err == nil {
			succeeded++
		}
	}
	if succeeded != 1 {
		t.Fatalf("%d competing edits succeeded", succeeded)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(data), "result-") {
		t.Fatalf("final file=%s, %v", data, err)
	}
}

func TestFileMutationRejectsChangedSourceAndCanceledCommit(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	path := filepath.Join(dir, "file")
	if err := os.WriteFile(path, []byte("initial"), 0600); err != nil {
		t.Fatal(err)
	}
	info, _, err := mutationSource(root, "file")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("new external value"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := commitMutation(t.Context(), root, "file", info, "stale"); err == nil {
		t.Fatal("overwrote external edit")
	}
	if err := commitMutation(t.Context(), root, "file", nil, "stale"); err == nil {
		t.Fatal("overwrote concurrently created file")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := commitMutation(ctx, root, "new", nil, "stale"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled commit: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "new external value" {
		t.Fatalf("external edit lost: %q %v", data, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("unexpected files %v, %v", entries, err)
	}
}

func TestFilePatchBoundsPreviewAndPreservesContents(t *testing.T) {
	dir := t.TempDir()
	text := strings.Repeat("x\n", 100000)
	args, _ := json.Marshal(map[string]string{"path": "large.txt", "content": text})
	output, err := (writeTool{}).Execute(t.Context(), dir, args)
	if err != nil {
		t.Fatal(err)
	}
	payload := output.Data.(map[string]any)
	hunk := payload["structuredPatch"].([]map[string]any)[0]
	if payload["content"] != text || hunk["newLines"] != 100000 || hunk["truncated"] != true || len(hunk["lines"].([]string)) != maxToolLines {
		t.Fatalf("preview lines=%d total=%v", len(hunk["lines"].([]string)), hunk["newLines"])
	}
	if data, err := os.ReadFile(filepath.Join(dir, "large.txt")); err != nil || string(data) != text {
		t.Fatalf("file size=%d, error=%v", len(data), err)
	}
}

func TestShellUsesEmbeddedRipgrepOnlyInChild(t *testing.T) {
	root := filepath.Join(t.TempDir(), "工作 目录")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "file.txt"), []byte("中文结果\n"), 0600); err != nil {
		t.Fatal(err)
	}
	before := os.Getenv("PATH")
	rg, err := ripgrep.Path()
	if err != nil {
		t.Fatal(err)
	}
	shell := contracts.DefaultShell()
	if (runtime.GOOS == "windows") != (shell == "fastsh") {
		t.Fatalf("wrong default shell %q", shell)
	}
	prompt := EnvironmentInstructions(shell)
	for _, s := range []string{runtime.GOOS, shell, "rg --files"} {
		if !strings.Contains(prompt, s) {
			t.Fatalf("missing %q in %s", s, prompt)
		}
	}
	for _, dialect := range []string{"bash", "fastsh"} {
		if dialect == "fastsh" && runtime.GOOS != "windows" {
			continue
		}
		t.Run(dialect, func(t *testing.T) {
			env := map[string]string{"PATH": root}
			cmd, err := newShellCommand(t.Context(), root, dialect, "rg --version", env)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(cmd.Env, "PATH="+filepath.Dir(rg)+string(os.PathListSeparator)+root) {
				t.Fatalf("private rg missing from child PATH")
			}
			got, err := executeShell(t, t.Context(), root, dialect, "rg --version; rg --files; rg -n -g '*.txt' 中文 .", env, 30*time.Second, nil)
			if err != nil || !strings.Contains(got.Text, "ripgrep 15.2.0") || !strings.Contains(got.Text, "file.txt") || !strings.Contains(got.Text, "file.txt:1:中文结果") {
				t.Fatalf("rg result %s, %v", got.Text, err)
			}
			if before != os.Getenv("PATH") || env["PATH"] != root {
				t.Fatal("PATH escaped the child")
			}
		})
	}
}

func TestShellCancellationProfilesAndOutput(t *testing.T) {
	root := t.TempDir()
	profile := filepath.Join(root, "profile.sh")
	if err := os.WriteFile(profile, []byte("printf profile-was-loaded"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASH_ENV", profile)
	out, err := executeShell(t, t.Context(), root, contracts.DefaultShell(), `printf '你好' > shell.txt; printf out; printf err >&2; exit 7`, map[string]string{"BASH_ENV": profile}, 10*time.Second, nil)
	if err == nil || !strings.Contains(err.Error(), "7") || out.Data == nil {
		t.Fatalf("exit status: %q %v", out.Text, err)
	}
	data := out.Data.(map[string]any)
	if data["stdout"] != "out" || data["stderr"] != "err" || data["interrupted"] != false {
		t.Fatalf("shell: %+v", data)
	}
	if got, err := os.ReadFile(filepath.Join(root, "shell.txt")); err != nil || string(got) != "你好" {
		t.Fatalf("cwd: %q %v", got, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = executeShell(t, ctx, root, contracts.DefaultShell(), "printf start; sleep 30", nil, 30*time.Second, nil)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestFastshCompoundCommandWithEmptyPath(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows fastsh")
	}
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "中文 demo"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "")
	env := map[string]string{"PATH": "", "GCODE_TEST_VALUE": "中文 value"}
	cmd := `cd '中文 demo' && printf '%s' "$GCODE_TEST_VALUE" > notes.txt && rg value notes.txt | head -1`
	out, err := executeShell(t, t.Context(), root, contracts.DefaultShell(), cmd, env, 10*time.Second, nil)
	if err != nil || strings.TrimSpace(out.Text) != "中文 value" {
		t.Fatalf("pipeline: %q %v", out.Text, err)
	}
	out, err = executeShell(t, t.Context(), root, contracts.DefaultShell(), "rg missing '中文 demo/notes.txt' && echo unexpected", env, 10*time.Second, nil)
	if err == nil || !strings.Contains(err.Error(), "exit status 1") || strings.Contains(out.Text, "unexpected") {
		t.Fatalf("short circuit: %q %v", out.Text, err)
	}
	if _, err := newShellCommand(t.Context(), root, "powershell", "echo unexpected", nil); err == nil {
		t.Fatal("unexpected PowerShell support")
	}
}

func TestEditRejectsPartialCompatibilityExpansion(t *testing.T) {
	replacement := "x"
	if _, _, err := applyTextEdits(t.Context(), "Ａ ﬁ", []textEdit{{OldText: "f", NewText: &replacement}}); err == nil {
		t.Fatal("partial ligature silently rewritten")
	}
}
