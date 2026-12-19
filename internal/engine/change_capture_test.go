package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestToolEventsRejectRetiredRunOwnership(t *testing.T) {
	core := newChangeCore(t, t.TempDir())
	core.runs["session"] = &activeRun{id: "replacement"}
	err := core.applyAgentEvent("session", "run", agent.ToolStarted{Call: model.Call{ID: "stale", Name: "shell", Arguments: `{"command":"echo"}`}})
	if err != context.Canceled || len(core.state.Messages["session"][0].Blocks) != 0 {
		t.Fatalf("retired worker mutated the replacement run: %v", err)
	}
	delete(core.runs, "session")
	if err := core.applyAgentEvent("session", "run", agent.MessageDelta{Text: "late"}); err != context.Canceled {
		t.Fatal("retired worker without owner was accepted")
	}
}

// newChangeCore builds the smallest engine that owns one session with a working
// directory and an active run, which is all change tracking needs.
func newChangeCore(t *testing.T, dir string) *Engine {
	t.Helper()
	core := &Engine{
		state: contracts.Snapshot{
			Messages: map[string][]contracts.Message{},
			Sessions: []contracts.Session{{ID: "session", ProjectID: "project", CWD: dir}},
		},
		runs: map[string]*activeRun{"session": {id: "run", edits: map[string]editBefore{}}},
		done: make(chan struct{}),
	}
	if err := core.applyAgentEvent("session", "run", agent.MessageStarted{}); err != nil {
		t.Fatal(err)
	}
	return core
}

func applyChangeEvent(t *testing.T, core *Engine, event agent.Event) {
	t.Helper()
	if err := core.applyAgentEvent("session", "run", event); err != nil {
		t.Fatal(err)
	}
}

// runExecTool opens a shell-tool call, applies the write the command would have
// done, and closes the call, mirroring the event order the agent emits.
func runExecTool(t *testing.T, core *Engine, callID string, write func()) {
	t.Helper()
	call := model.Call{ID: callID, Name: "shell", Arguments: `{"command":"write"}`}
	applyChangeEvent(t, core, agent.ToolStarted{Call: call})
	write()
	applyChangeEvent(t, core, agent.ToolEnded{Call: call, Output: "ok"})
}

func TestChangeCaptureRecordsShellWritesAndRemovals(t *testing.T) {
	dir := t.TempDir()
	core := newChangeCore(t, dir)
	overwritten := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(overwritten, []byte("before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	created := filepath.Join(dir, "nested", "fresh.txt")
	if err := os.MkdirAll(filepath.Dir(created), 0o700); err != nil {
		t.Fatal(err)
	}
	removed := filepath.Join(dir, "doomed.txt")
	if err := os.WriteFile(removed, []byte("gone\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runExecTool(t, core, "call-shell", func() {
		if err := os.WriteFile(overwritten, []byte("hi\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(created, []byte("new\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(removed); err != nil {
			t.Fatal(err)
		}
	})
	if len(core.state.Changes) != 3 {
		t.Fatalf("shell writes produced %d changes: %+v", len(core.state.Changes), core.state.Changes)
	}
	changed := map[string]contracts.Change{}
	for _, change := range core.state.Changes {
		if change.SessionID != "session" || change.ProjectID != "project" {
			t.Fatalf("change lost its owner: %+v", change)
		}
		changed[change.Path] = change
	}
	modified, ok := changed["file.txt"]
	if !ok || modified.Status != "modified" || modified.OldContent != "before\n" || modified.NewContent != "hi\n" {
		t.Fatalf("overwritten file was not captured: %+v", modified)
	}
	if modified.Additions != 1 || modified.Deletions != 1 || len(modified.Hunks) != 1 ||
		modified.Hunks[0].Lines[0].Kind != "deletion" || modified.Hunks[0].Lines[1].Text != "hi" {
		t.Fatalf("overwritten file has no content diff: %+v", modified)
	}
	added, ok := changed["nested/fresh.txt"]
	if !ok || added.Status != "added" || added.NewContent != "new\n" || added.Deletions != 0 || added.Additions != 1 {
		t.Fatalf("created file was not captured: %+v", added)
	}
	deleted, ok := changed["doomed.txt"]
	if !ok || deleted.Status != "deleted" || deleted.OldContent != "gone\n" || deleted.NewContent != "" || deleted.Deletions != 1 || deleted.Additions != 0 {
		t.Fatalf("deleted file was not captured: %+v", deleted)
	}
	// A command keeps its writes in the change list instead of pretending to be
	// a file edit on the tool block.
	if tool := core.state.Messages["session"][0].Blocks[0].Tool; tool == nil || tool.Diff != nil {
		t.Fatalf("shell call was reported as a file edit: %+v", tool)
	}
}

func TestChangeCaptureKeepsWriteAndEditBehaviour(t *testing.T) {
	for _, test := range []struct {
		name, tool, arguments, before, after, status string
	}{
		{"write creates", "write", `{"path":"note.md","content":"after\n"}`, "", "after\n", "added"},
		{"edit modifies", "edit", `{"path":"note.md","edits":[{"oldText":"before","newText":"after"}]}`, "before\n", "after\n", "modified"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			core := newChangeCore(t, dir)
			path := filepath.Join(dir, "note.md")
			if test.before != "" {
				if err := os.WriteFile(path, []byte(test.before), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			call := model.Call{ID: "call-edit", Name: test.tool, Arguments: test.arguments}
			applyChangeEvent(t, core, agent.ToolStarted{Call: call})
			if err := os.WriteFile(path, []byte(test.after), 0o600); err != nil {
				t.Fatal(err)
			}
			applyChangeEvent(t, core, agent.ToolEnded{Call: call, Output: "ok"})
			if len(core.state.Changes) != 1 {
				t.Fatalf("%s produced %d changes: %+v", test.tool, len(core.state.Changes), core.state.Changes)
			}
			change := core.state.Changes[0]
			if change.ID != call.ID || change.Path != "note.md" || change.Status != test.status || change.NewContent != test.after {
				t.Fatalf("%s change differs from the previous record: %+v", test.tool, change)
			}
			if change.Additions != 1 || change.Deletions != len(splitDiffLines(test.before)) || len(change.Hunks) != 1 {
				t.Fatalf("%s lost its content diff: %+v", test.tool, change)
			}
			tool := core.state.Messages["session"][0].Blocks[0].Tool
			if tool == nil || tool.Diff == nil || tool.Diff.ID != call.ID || tool.Kind != contracts.ToolKindFor(test.tool) {
				t.Fatalf("%s block lost its change: %+v", test.tool, tool)
			}
		})
	}
}

func TestChangeCaptureReplacesRepeatedWritesInOneTurn(t *testing.T) {
	dir := t.TempDir()
	core := newChangeCore(t, dir)
	path := filepath.Join(dir, "out.txt")
	runExecTool(t, core, "call-first", func() {
		if err := os.WriteFile(path, []byte("one\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	applyChangeEvent(t, core, agent.ToolStarted{Call: model.Call{ID: "call-write", Name: "write", Arguments: `{"path":"out.txt","content":"two\n"}`}})
	if err := os.WriteFile(path, []byte("two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	applyChangeEvent(t, core, agent.ToolEnded{Call: model.Call{ID: "call-write", Name: "write"}, Output: "ok"})
	runExecTool(t, core, "call-last", func() {
		if err := os.WriteFile(path, []byte("three\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	if len(core.state.Changes) != 1 {
		t.Fatalf("one path kept %d change rows: %+v", len(core.state.Changes), core.state.Changes)
	}
	change := core.state.Changes[0]
	if change.Path != "out.txt" || change.NewContent != "three\n" || change.OldContent != "" ||
		change.ID != "call-first:out.txt" || change.Additions != 1 || change.Deletions != 0 {
		t.Fatalf("the latest write did not replace the earlier row: %+v", change)
	}
}

func TestChangeCaptureAggregatesTurnsAndPreservesIndividualToolDiffs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(path, []byte("original\n"), 0600); err != nil {
		t.Fatal(err)
	}
	core := newChangeCore(t, dir)
	for turn, text := range []string{"intermediate\n", "latest\n"} {
		if turn > 0 {
			core.runs["session"] = &activeRun{id: "run", edits: map[string]editBefore{}}
			applyChangeEvent(t, core, agent.MessageStarted{})
		}
		call := model.Call{ID: fmt.Sprint(turn), Name: "write", Arguments: `{"path":"file.txt"}`}
		applyChangeEvent(t, core, agent.ToolStarted{Call: call})
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		applyChangeEvent(t, core, agent.ToolEnded{Call: call})
	}
	if len(core.state.Changes) != 1 || core.state.Changes[0].OldContent != "original\n" || core.state.Changes[0].NewContent != "latest\n" {
		t.Fatalf("cross-turn bodies were duplicated or baseline lost: %+v", core.state.Changes)
	}
	messages := core.state.Messages["session"]
	blocks := []contracts.Block{messages[0].Blocks[0], messages[1].Blocks[0]}
	if blocks[0].Tool.Diff.OldContent != "original\n" || blocks[0].Tool.Diff.NewContent != "intermediate\n" || blocks[1].Tool.Diff.OldContent != "intermediate\n" {
		t.Fatal("net projection changed historical tool diffs")
	}
}

func TestChangeCaptureStaysInsideItsScanLimits(t *testing.T) {
	dir := t.TempDir()
	// A file beyond the depth limit and a file beyond the size limit stay
	// unreported instead of stalling or crashing the engine.
	deep := filepath.Join(dir, strings.Repeat("level/", changeScanDepth+1))
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	deepFile := filepath.Join(deep, "deep.txt")
	large := filepath.Join(dir, "large.bin")
	if err := os.WriteFile(large, make([]byte, changeScanFile+1), 0o600); err != nil {
		t.Fatal(err)
	}
	core := newChangeCore(t, dir)
	runExecTool(t, core, "call-limits", func() {
		if err := os.WriteFile(deepFile, []byte("deep\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(large, []byte("small now\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	for _, change := range core.state.Changes {
		if change.Path == filepath.ToSlash(filepath.Join(strings.Repeat("level/", changeScanDepth+1), "deep.txt")) {
			t.Fatalf("the depth limit did not hold: %+v", change)
		}
	}
	if len(core.state.Changes) != 1 {
		t.Fatalf("limit case reported %d changes: %+v", len(core.state.Changes), core.state.Changes)
	}
	// The large file is still a known write, but its bytes stayed over the
	// tracking limits, so the change carries the status without a content diff.
	change := core.state.Changes[0]
	if change.Path != "large.bin" || change.Status != "modified" || change.Hunks != nil ||
		change.OldContent != "" || change.NewContent != "" || change.Additions != 0 || change.Deletions != 0 {
		t.Fatalf("oversized file claimed a content diff: %+v", change)
	}
}

func TestChangeCaptureDoesNotGuessBeyondATruncatedBaseline(t *testing.T) {
	dir := t.TempDir()
	for i := range changeScanFiles + 8 {
		name := filepath.Join(dir, fmt.Sprintf("file-%03d.txt", i))
		if err := os.WriteFile(name, []byte("stale\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tree := captureTree(dir)
	if !tree.cutOff || len(tree.files) != changeScanFiles {
		t.Fatalf("the file limit did not cap the snapshot: %d files, cut off %v", len(tree.files), tree.cutOff)
	}
	core := newChangeCore(t, dir)
	// Nothing is written, so a truncated baseline must not turn the files it
	// never recorded into reported changes.
	runExecTool(t, core, "call-idle", func() {})
	if len(core.state.Changes) != 0 {
		t.Fatalf("a truncated baseline invented %d changes: %+v", len(core.state.Changes), core.state.Changes)
	}
}

func TestChangeCaptureFollowsRealShellRedirection(t *testing.T) {
	dir := t.TempDir()
	core := newChangeCore(t, dir)
	tools, closeTools, _ := agent.RunToolSetWithTasks(t.Context())
	defer closeTools()
	var shell agent.Tool
	for _, tool := range tools {
		if tool.Definition().Name == "shell" {
			shell = tool
			break
		}
	}
	if shell == nil {
		t.Fatal("the shell tool is unavailable")
	}
	call := model.Call{ID: "call-real-shell", Name: "shell", Arguments: `{"command":"echo hi > file.txt","description":"Write text using shell redirection"}`}
	applyChangeEvent(t, core, agent.ToolStarted{Call: call})
	output, err := shell.Execute(t.Context(), dir, json.RawMessage(call.Arguments))
	applyChangeEvent(t, core, agent.ToolEnded{Call: call, Output: output.Text, Data: output.Data, Error: err != nil})
	if err != nil {
		t.Fatalf("shell command failed: %v", err)
	}
	if len(core.state.Changes) != 1 {
		t.Fatalf("shell redirection produced %d changes: %+v", len(core.state.Changes), core.state.Changes)
	}
	change := core.state.Changes[0]
	if change.Path != "file.txt" || change.Status != "added" || strings.ReplaceAll(change.NewContent, "\r\n", "\n") != "hi\n" || change.Additions != 1 || len(change.Hunks) != 1 {
		t.Fatalf("shell redirection was not tracked: %+v", change)
	}
}

func TestChangeCaptureReplySummaryMergesToolsAndDropsRestoredFiles(t *testing.T) {
	dir := t.TempDir()
	core := newChangeCore(t, dir)
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("edited.txt", "original\n")
	write("restored.txt", "restore me\n")
	runExecTool(t, core, "first", func() {
		write("edited.txt", "intermediate version\n")
		write("restored.txt", "temporary version\n")
		write("added.txt", "created\n")
	})
	runExecTool(t, core, "second", func() {
		write("edited.txt", "final version\n")
		write("restored.txt", "restore me\n")
	})
	got := summarizeReplyFiles(core.runs["session"].replyChanges)
	want := []contracts.ReplyFileChange{
		{Path: "added.txt", Status: "added", Additions: 1, HasDiff: true, After: "created\n"},
		{Path: "edited.txt", Status: "modified", Additions: 1, Deletions: 1, HasDiff: true, Before: "original\n", After: "final version\n"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("summary = %+v, want %+v", got, want)
	}
	if len(core.state.Messages["session"][0].FileChanges) != 0 {
		t.Fatal("an active reply should not publish a final file summary")
	}
}

func TestChangeCaptureUsesContentsWhenTimestampsArePreserved(t *testing.T) {
	dir := t.TempDir()
	core := newChangeCore(t, dir)
	stamp := time.Unix(1700000000, 0)
	write := func(path, text string) {
		t.Helper()
		name := filepath.Join(dir, path)
		if err := os.WriteFile(name, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(name, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	write("changed.txt", "old")
	runExecTool(t, core, "preserve-time", func() {
		write("changed.txt", "new")
		write("copy.txt", "created with preserved mtime")
	})
	got := summarizeReplyFiles(core.runs["session"].replyChanges)
	if len(got) != 2 || got[0].Status != "modified" || got[0].Before != "old" || got[0].After != "new" || got[1].Status != "added" || got[1].Path != "copy.txt" {
		t.Fatalf("lost changes: %+v", got)
	}
}
