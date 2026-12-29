package agent

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readForMutation(t *testing.T, root, name string) *fileVersions {
	t.Helper()
	v := new(fileVersions)
	raw, err := json.Marshal(map[string]string{"path": name})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = (readTool{versions: v}).Execute(t.Context(), root, raw); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestFileVersionProtection(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "file")
	save := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	save("one\ntwo\nthree")
	_, owner := NewToolSet(t.Context(), RunToolOptions{})
	defer owner.Close()
	call := func(name, args, want string) {
		t.Helper()
		for _, tool := range owner.Tools("") {
			if tool.Definition().Name != name {
				continue
			}
			_, err := tool.Execute(t.Context(), root, json.RawMessage(args))
			if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
				t.Fatalf("%s %s: got %v, want %q", name, args, err, want)
			}
			return
		}
		t.Fatalf("missing tool %s", name)
	}
	const write = `{"path":"file","content":"done"}`
	const edit = `{"path":"file","edits":[{"oldText":"two","newText":"TWO"}]}`
	const read = `{"path":"file"}`
	call("write", write, "read")
	call("edit", edit, "read")
	call("read", `{"path":"file","offset":2,"limit":1}`, "")
	call("write", write, "entire")
	call("edit", edit, "")
	call("write", write, "entire")
	call("read", read, "")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	save("ONE\ntwo\nthree")
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	call("edit", edit, "changed")
	call("write", write, "changed")
	if b, err := os.ReadFile(path); err != nil || string(b) != "ONE\ntwo\nthree" {
		t.Fatalf("%q %v", b, err)
	}
	call("read", `{"path":"file","offset":3}`, "")
	call("read", `{"path":"file","limit":1}`, "")
	call("write", write, "entire")
	call("read", `{"path":"file","offset":2,"limit":1}`, "")
	call("write", write, "")
	call("edit", `{"path":"file","edits":[{"oldText":"done","newText":"ok"}]}`, "")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	call("write", write, "changed")
	if _, err := (readTool{versions: &owner.versions}).Execute(t.Context(), root, json.RawMessage(read)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}
	call("write", write, "")
}

func TestFileVersionsIsolateSessions(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "file")
	if err := os.WriteFile(path, []byte("first second"), 0600); err != nil {
		t.Fatal(err)
	}
	a := readForMutation(t, root, "file")
	b := readForMutation(t, root, "file")
	if _, err := (editTool{a}).Execute(t.Context(), root, json.RawMessage(`{"path":"file","edits":[{"oldText":"first","newText":"FIRST"}]}`)); err != nil {
		t.Fatal(err)
	}
	patch := json.RawMessage(`{"path":"file","edits":[{"oldText":"second","newText":"SECOND","replace_all":true}]}`)
	if _, err := (editTool{b}).Execute(t.Context(), root, patch); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("stale edit: %v", err)
	}
	if _, err := (readTool{versions: b}).Execute(t.Context(), root, json.RawMessage(`{"path":"file"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := (editTool{b}).Execute(t.Context(), root, patch); err != nil {
		t.Fatal(err)
	}
	if _, err := (writeTool{a}).Execute(t.Context(), root, json.RawMessage(`{"path":"file","content":"lost"}`)); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("stale write: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "FIRST SECOND" {
		t.Fatalf("content=%q err=%v", data, err)
	}
}
