package contracts

import "testing"

func TestTaskToolKinds(t *testing.T) {
	for name, want := range map[string]ToolKind{
		"task_status": ToolTaskStatus,
		"task_output": ToolTaskOutput,
		"task_stop":   ToolTaskStop,
		"bash_output": ToolUnknown,
		"kill_shell":  ToolUnknown,
	} {
		t.Run(name, func(t *testing.T) {
			if got := ToolKindFor(name); got != want {
				t.Fatalf("ToolKindFor(%q) = %q, want %q", name, got, want)
			}
		})
	}
}

func TestActivitySummaryUsesInvocationIdentityAndUniqueEditedPaths(t *testing.T) {
	one := 1
	blocks := []Block{
		{ID: "thought", Kind: "reasoning", Text: "Inspect the failing check"},
		{Kind: "toolCall", Tool: &ToolCall{ID: "exec", Kind: ToolExec, Name: "Bash", Status: "working"}},
		{Kind: "toolResult", Tool: &ToolCall{ID: "exec", Status: "failed", ExitCode: &one}},
		{Kind: "tool", Tool: &ToolCall{ID: "read1", Kind: ToolReadFile, Path: "a.go"}},
		{Kind: "tool", Tool: &ToolCall{ID: "read2", Kind: ToolReadFile, Path: "a.go"}},
		{Kind: "tool", Tool: &ToolCall{ID: "write", Kind: ToolWriteFile, Path: "a.go"}},
		{Kind: "tool", Tool: &ToolCall{ID: "edit", Kind: ToolEditFile, Path: "a.go"}},
		{Kind: "tool", Tool: &ToolCall{ID: "edit-next", Kind: ToolEditFile, Diff: &Change{Path: "b.go"}}},
		{Kind: "tool", Tool: &ToolCall{ID: "web", Kind: ToolWebSearch}},
		{Kind: "subagent", Subagent: &Subagent{ID: "child"}},
	}
	summary := SummarizeActivity(blocks)
	if summary.ToolCalls != 8 || summary.Commands != 1 || summary.Reads != 2 || summary.EditedFiles != 2 || summary.Searches != 1 || summary.Failed != 1 || summary.Other != 1 || summary.Subagents != 1 {
		t.Fatalf("incorrect activity counts: %+v", summary)
	}
	want := "Thought process, Ran 1 command, edited 2 files, read 2 files, searched 1 time, called 1 tool, 1 failed"
	if summary.Label() != want {
		t.Fatalf("label=%q, want %q", summary.Label(), want)
	}
}

func TestActivitySummaryCountsHooksAndNotes(t *testing.T) {
	summary := SummarizeActivity([]Block{{Kind: "text", Text: "intermediate note"}, {Kind: "hook", Hook: &HookRecord{}}, {Kind: "tool", Tool: &ToolCall{ID: "read", Kind: ToolReadFile}}})
	if summary.Notes != 1 || summary.Reads != 1 || summary.Hooks != 1 {
		t.Fatalf("activity counts = %+v", summary)
	}
	if (ActivitySummary{Thoughts: 1}).Label() != "Thought process" || (ActivitySummary{Notes: 2}).Label() != "2 progress updates" || (ActivitySummary{}).Label() != "" {
		t.Fatal("thought/note-only labels diverged from source")
	}
}
