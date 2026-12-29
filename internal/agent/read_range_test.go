package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gcode/internal/model"
)

func TestReadUsesLocalFilesOutsideWorkspace(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "技能 目录", "SKILL.md")
	if err := os.Mkdir(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("\ufeffone\r\ntwo\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	absolute := filepath.ToSlash(file)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", dir)
		absolute = "/" + absolute
	} else {
		t.Setenv("HOME", dir)
	}
	local := url.URL{Scheme: "file", Path: absolute}
	for _, path := range []string{file, local.String(), "~/技能 目录/SKILL.md"} {
		got, err := executeRead(t, t.TempDir(), map[string]any{"path": path})
		if err != nil || got.Text != "\ufeffone\r\ntwo\r\n" {
			t.Fatalf("%q=%q, %v", path, got.Text, err)
		}
	}
	for _, path := range []string{"file://remote.example/no-network", "file://localhost/secret?query=true", ""} {
		if _, err := executeRead(t, t.TempDir(), map[string]any{"path": path}); err == nil {
			t.Fatalf("accepted %q", path)
		}
	}
}

func TestReadAndEditResolveExistingSpellingsOnly(t *testing.T) {
	root := t.TempDir()
	for actual, requested := range map[string]string{
		"截图 09.10\u202fPM.txt":      "截图 09.10 PM.txt",
		"我们 一起.txt":                 "我们\u3000一起.txt",
		"Capture d’e\u0301cran.txt": "Capture d'écran.txt",
	} {
		path := filepath.Join(root, actual)
		if err := os.WriteFile(path, []byte("existing"), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := executeRead(t, root, map[string]any{"path": requested})
		if err != nil || got.Text != "existing" {
			t.Fatalf("%q=%q %v", requested, got.Text, err)
		}
		args, _ := json.Marshal(map[string]any{"path": requested, "edits": []map[string]string{{"oldText": "existing", "newText": "edited"}}})
		versions := readForMutation(t, root, requested)
		if _, err = (editTool{versions}).Execute(t.Context(), root, args); err != nil {
			t.Fatal(err)
		}
		args, _ = json.Marshal(map[string]string{"path": requested, "content": "new"})
		if _, err = (writeTool{versions}).Execute(t.Context(), root, args); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "edited" {
			t.Fatalf("%q=%q %v", actual, data, err)
		}
		got, err = executeRead(t, root, map[string]any{"path": requested})
		if err != nil || got.Text != "new" {
			t.Fatalf("%q=%q %v", requested, got.Text, err)
		}
	}
}

func TestReadStreamsOversizedInputAndPreservesSelectedRange(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input.txt")
	giant := strings.Repeat("长", 6<<20)
	if err := os.WriteFile(input, []byte("prefix\n"+giant+"\nnext\nsuffix"), 0600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "range.txt")
	tools, taskSet := NewToolSet(t.Context(), RunToolOptions{
		OpenOutput: func(context.Context) (io.WriteCloser, string, error) {
			file, err := os.OpenFile(output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			return file, output, err
		},
	})
	defer taskSet.Close()
	reader := ownedTool(t, tools, "read")
	first, err := reader.Execute(t.Context(), dir, json.RawMessage(`{"path":"input.txt","offset":2,"limit":2}`))
	if err != nil || first.OutputFile != output || !strings.Contains(first.Text, "Line 2 is 18874368 bytes") {
		t.Fatalf("oversized result=%q file=%q err=%v", first.Text, first.OutputFile, err)
	}
	if data, err := os.ReadFile(output); err != nil || string(data) != giant+"\nnext" {
		t.Fatalf("persisted bytes=%d, err=%v", len(data), err)
	}
	got, err := reader.Execute(t.Context(), dir, json.RawMessage(`{"path":"input.txt","offset":3}`))
	if err != nil || got.Text != "next\nsuffix" || got.OutputFile != "" {
		t.Fatalf("tail=%q, file=%q, err=%v", got.Text, got.OutputFile, err)
	}
	if _, err := reader.Execute(t.Context(), dir, json.RawMessage(`{"path":"input.txt","offset":5}`)); err == nil {
		t.Fatal("accepted offset past EOF")
	}
}

func TestReadLineAndByteLimits(t *testing.T) {
	dir := t.TempDir()
	full := strings.Repeat("a\n", maxToolLines)
	bytesCap := strings.Repeat("a", maxToolBytes)
	for _, tc := range []struct{ name, text, want, notice string }{
		{"empty", "", "", ""},
		{"line boundary", full, full, ""},
		{"byte boundary", bytesCap, bytesCap, ""},
		{"byte truncation", bytesCap + "\nnext", bytesCap, "offset=2"},
		{"line truncation", full + "next", strings.TrimSuffix(full, "\n"), "offset=2001"},
		{"whole lines", "first\n" + bytesCap, "first", "offset=2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, "file.txt")
			if err := os.WriteFile(path, []byte(tc.text), 0600); err != nil {
				t.Fatal(err)
			}
			out, err := executeRead(t, dir, map[string]any{"path": "file.txt"})
			if err != nil {
				t.Fatal(err)
			}
			content := out.Data.(map[string]any)["file"].(map[string]any)["content"]
			if content != tc.want || tc.notice == "" && out.Text != tc.want || !strings.Contains(out.Text, tc.notice) {
				t.Fatalf("got %d bytes ending %q, want %d bytes and %q", len(out.Text), out.Text[max(0, len(out.Text)-100):], len(tc.want), tc.notice)
			}
		})
	}
}

func BenchmarkReadLogPage(b *testing.B) {
	log := strings.Repeat("2026-12-29 INFO completed item\n", 500000)
	b.SetBytes(int64(len(log)))
	for b.Loop() {
		r := bufio.NewReaderSize(strings.NewReader(log), maxToolBytes+2)
		result, err := new(readCoverage).readText(b.Context(), r, "log", 1, 100, &boundedOutput{})
		if err != nil || !strings.Contains(result.Text, "1-100 of 500001") {
			b.Fatalf("bad page: %v %s", err, result.Text)
		}
	}
}

func TestReadPageCountsRemainingLinesAcrossBuffers(t *testing.T) {
	for _, tail := range []string{"", "\n", "last", strings.Repeat("中文\r\n", 20000), strings.Repeat("x", maxToolBytes*3) + "\nend"} {
		r := bufio.NewReaderSize(strings.NewReader("skip\npage\n"+tail), maxToolBytes+2)
		result, err := new(readCoverage).readText(t.Context(), r, "log", 2, 1, &boundedOutput{})
		want := readPage("page", 2, 1, 3+strings.Count(tail, "\n"))
		if err != nil || result.Text != want {
			t.Fatalf("tail length=%d got %q, %v want %q", len(tail), result.Text, err, want)
		}
	}
}

func TestReadFullPageKeepsAllLinesAndUnannotatedOutput(t *testing.T) {
	dir := t.TempDir()
	page := strings.TrimSuffix(strings.Repeat("value\n", maxToolLines), "\n")
	if err := os.WriteFile(filepath.Join(dir, "input.txt"), []byte(page+"\nmore"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "page.txt")
	tools, taskSet := NewToolSet(t.Context(), RunToolOptions{
		OpenOutput: func(context.Context) (io.WriteCloser, string, error) {
			file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
			return file, path, err
		},
	})
	defer taskSet.Close()
	call := model.Call{ID: "page", Name: "read", Arguments: `{"path":"input.txt","limit":2000}`}
	result, err := ownedTool(t, tools, "read").Execute(t.Context(), dir, json.RawMessage(call.Arguments))
	if err != nil {
		t.Fatal(err)
	}
	msg, err := prepareToolResult(t.Context(), nil, nil, call, model.Message{Role: "tool", CallID: call.ID, Text: result.Text, OutputFile: result.OutputFile})
	if err != nil || !strings.Contains(msg.Text, page) || !strings.Contains(msg.Text, "offset=2001") || msg.OutputFile != path {
		t.Fatalf("requested page was truncated twice: %v, output=%q, bytes=%d", err, msg.OutputFile, len(msg.Text))
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != page {
		t.Fatalf("full output contains metadata or unrequested data: %v, bytes=%d", err, len(data))
	}
}

func TestReadDeduplicatesIdenticalStreamsOnly(t *testing.T) {
	dir := t.TempDir()
	reader := readTool{versions: new(fileVersions), openOutput: func(context.Context) (io.WriteCloser, string, error) {
		f, err := os.CreateTemp(dir, "page-")
		if err != nil {
			return nil, "", err
		}
		return f, f.Name(), nil
	}}
	var history []model.Message
	for i, tail := range []string{"one", "two", "two"} {
		content := strings.Repeat("0123456789\n", maxToolLines+1) + tail
		if err := os.WriteFile(filepath.Join(dir, "data"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		call := model.Call{ID: []string{"first", "second", "third"}[i], Name: "read", Arguments: `{"path":"data","limit":3000}`}
		out, err := reader.Execute(t.Context(), dir, json.RawMessage(call.Arguments))
		if err != nil {
			t.Fatal(err)
		}
		full, err := os.ReadFile(out.OutputFile)
		if err != nil || string(full) != content || out.ContentHash != resultHash(content) {
			t.Fatalf("unexpected stream content on read %d: %v", i, err)
		}
		prepared, err := prepareToolResult(t.Context(), nil, history, call, model.Message{
			Role: "tool", CallID: call.ID, Text: out.Text, OutputFile: out.OutputFile, ContentHash: out.ContentHash,
		})
		if err != nil {
			t.Fatal(err)
		}
		if i < 2 && !strings.Contains(prepared.Text, "Complete output saved to:") {
			t.Fatal("different suffixes must keep distinct results")
		}
		if i == 2 && !strings.Contains(prepared.Text, "tool result second") {
			t.Fatal("duplicate full file was not recognized")
		}
		history = append(history, prepared)
	}
}
