package engine

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestSessionChangeTextsPreserveEditUndoRenameAndDelete(t *testing.T) {
	a, b, c := strings.Repeat("甲", 180), strings.Repeat("乙", 180), strings.Repeat("丙", 180)
	edit := func(path, oldPath, status, before, after string) contracts.Block {
		return contracts.Block{Kind: "tool", Tool: &contracts.ToolCall{Name: "Edit", Diff: &contracts.Change{
			Path: path, OldPath: oldPath, Status: status, OldContent: before, NewContent: after,
			Hunks: []contracts.DiffHunk{{Header: path, Lines: []contracts.DiffLine{{Kind: "added", Text: status}}}},
		}}}
	}
	disk := sessionDisk{
		Changes: []contracts.Change{{Path: "new.go", OldPath: "a.go", Status: "deleted", OldContent: a}},
		Messages: []contracts.Message{
			{Blocks: []contracts.Block{edit("a.go", "", "modified", a, b), edit("a.go", "", "modified", b, c)},
				FileChanges: []contracts.ReplyFileChange{{Path: "a.go", HasDiff: true, Before: a, After: c}}},
			{Blocks: []contracts.Block{edit("a.go", "", "modified", c, a), edit("new.go", "a.go", "renamed", a, a), edit("new.go", "", "deleted", a, "")}},
		},
	}
	want, err := json.Marshal(disk)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := (&Engine{}).marshalSessionRecord(disk)
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{a, b, c} {
		if bytes.Count(raw, []byte(content)) != 1 {
			t.Fatal("file version was not stored once")
		}
	}
	var restored sessionDisk
	if err := decodeSessionRecord(raw, &restored); err != nil {
		t.Fatal(err)
	}
	for _, value := range []sessionDisk{disk, restored} {
		got, err := json.Marshal(value)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal("a tool card, reply, or cumulative change was altered")
		}
	}
	restored.Changes[0].OldContent = "new panel content"
	if restored.Messages[0].Blocks[0].Tool.Diff.OldContent != a || restored.Messages[0].FileChanges[0].Before != a {
		t.Fatal("updating the panel changed the historical edit")
	}
}

func TestSessionChangeTextsRejectInvalidReferences(t *testing.T) {
	for _, slots := range [][]int{{0, 0}, {-1, 0}, {0, 2}, {0, 1}} {
		d := sessionDisk{
			Changes:     []contracts.Change{{NewContent: "occupied"}},
			ChangeTexts: []storedChangeText{{Text: "shared", Slots: slots}},
		}
		if err := d.unpackChangeTexts(); err == nil {
			t.Fatalf("accepted invalid slots %v", slots)
		}
	}
}
