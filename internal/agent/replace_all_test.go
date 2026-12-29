package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditReplaceAllOriginalFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "file")
	const source = "\ufeffcat dog cat dog\r\ncat CAT dog\r\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	tool := editTool{versions: readForMutation(t, root, "file")}
	result, err := tool.Execute(t.Context(), root, json.RawMessage(`{"path":"file","edits":[
 {"oldText":"cat","newText":"dog","replace_all":true},
 {"oldText":"dog","newText":"fox","replace_all":true},
 {"oldText":"CAT","newText":"CAT\ncat"}
 ]}`))
	if err != nil {
		t.Fatal(err)
	}
	const want = "\ufeffdog fox dog fox\r\ndog CAT\r\ncat fox\r\n"
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want || !strings.Contains(result.Text, "7 replacements") {
		t.Fatalf("got %q, %q, %v", data, result.Text, err)
	}
	hunks := result.Data.(map[string]any)["structuredPatch"].([]map[string]any)
	if len(hunks) != 2 || hunks[0]["lines"].([]string)[1] != "+dog fox dog fox" {
		t.Fatalf("patch=%+v", hunks)
	}
}

func TestEditReplaceAllFailureIsAtomic(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "file")
	const source = "old old text “quoted”"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	tool := editTool{versions: readForMutation(t, root, "file")}
	for _, tc := range []struct{ name, edits, reason string }{
		{"default unique", `{"oldText":"old","newText":"new"}`, "more than once"},
		{"explicit false", `{"oldText":"old","newText":"new","replace_all":false}`, "more than once"},
		{"exact only", `{"oldText":"text","newText":"sample"},{"oldText":"\"quoted\"","newText":"new","replace_all":true}`, "did not match"},
		{"later overlap", `{"oldText":"old","newText":"new","replace_all":true},{"oldText":"old text","newText":"sample"}`, "overlap"},
		{"multiple all overlap", `{"oldText":"old","newText":"new","replace_all":true},{"oldText":"ld","newText":"x","replace_all":true}`, "overlap"},
		{"empty", `{"oldText":"","newText":"new","replace_all":true}`, "nonempty"},
		{"invalid type", `{"oldText":"old","newText":"new","replace_all":"true"}`, "bool"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tool.Execute(t.Context(), root, json.RawMessage(`{"path":"file","edits":[`+tc.edits+`]}`))
			if err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("want %q, got %v", tc.reason, err)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != source {
				t.Fatalf("file=%q, %v", got, err)
			}
		})
	}
}

func TestEditReplaceAllExactMatches(t *testing.T) {
	for _, tc := range []struct {
		source, target, insert, want string
		count                        int
	}{
		{"aaaaa", "aa", "b", "bba", 2},
		{"Ａ A A", "A", "", "Ａ  ", 2},
		{"a\r\nb\r\na\r\nb", "a\nb", "x\ny", "x\r\ny\r\nx\r\ny", 2},
		{"a\nb\nc", "\n", "", "abc", 2},
		{"甲甲甲", "甲", "甲甲", "甲甲甲甲甲甲", 3},
	} {
		got, _, count, err := applyTextEdits(t.Context(), tc.source, []textEdit{{OldText: tc.target, NewText: &tc.insert, ReplaceAll: true}})
		if err != nil || got != tc.want || count != tc.count {
			t.Errorf("source=%q, got %q, count=%d, err=%v", tc.source, got, count, err)
		}
	}
}

func TestEditReplaceAllOutputLimit(t *testing.T) {
	insert := strings.Repeat("b", 1024*1024)
	_, _, _, err := applyTextEdits(t.Context(), strings.Repeat("a", 128), []textEdit{{OldText: "a", NewText: &insert, ReplaceAll: true}})
	if err == nil || !strings.Contains(err.Error(), "32 MiB") {
		t.Fatalf("output limit: %v", err)
	}
}

func TestEditReplaceAllDenseMatches(t *testing.T) {
	const lines = maxToolLines + 1
	insert := "y"
	source := strings.Repeat("x\r\n", lines) + strings.Repeat("x", 100_000)
	got, hunks, count, err := applyTextEdits(t.Context(), source, []textEdit{{OldText: "x", NewText: &insert, ReplaceAll: true}})
	if err != nil || count != lines+100_000 || got != strings.ReplaceAll(source, "x", "y") || len(hunks) != maxToolLines || hunks[len(hunks)-1]["truncated"] != true {
		t.Fatalf("count=%d, hunks=%d, err=%v", count, len(hunks), err)
	}
}
