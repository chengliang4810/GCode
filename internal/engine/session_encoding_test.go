package engine

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestSessionEncodingMatchesCurrentRecordAcrossMutations(t *testing.T) {
	core := &Engine{}
	now := time.Now()
	disk := sessionDisk{Format: engineDiskFormat, SessionID: "session", RootID: "root", Session: contracts.Session{ID: "session"},
		Messages: []contracts.Message{{ID: "message", CreatedAt: now, Blocks: []contracts.Block{{Kind: "tool", Tool: &contracts.ToolCall{ID: "tool", Output: "original", FinishedAt: &now, Diff: &contracts.Change{NewContent: "first", Hunks: []contracts.DiffHunk{{Lines: []contracts.DiffLine{{Text: "line"}}}}}}}}}},
		History:  []model.Message{{Role: "assistant", Text: "history", Calls: []model.Call{{ID: "call", Arguments: `{"n":1}`}}}},
	}
	disk.Context = model.CloneMessages(disk.History)
	check := func() {
		t.Helper()
		got, err := core.marshalSessionRecord(disk)
		if err != nil {
			t.Fatal(err)
		}
		want, err := json.Marshal(disk)
		if err != nil {
			t.Fatal(err)
		}
		var a, b any
		if json.Unmarshal(got, &a) != nil || json.Unmarshal(want, &b) != nil || !reflect.DeepEqual(a, b) {
			t.Fatalf("cached encoding changed record semantics:\ngot %s\nwant %s", got, want)
		}
	}
	check()
	check()
	disk.Messages[0].Blocks[0].Tool.Diff.Hunks[0].Lines[0].Text = "edited in place"
	disk.Messages[0].Blocks[0].Tool.Output = "updated"
	disk.History[0].Calls[0].Arguments = `{"n":2}`
	disk.Context = nil
	check()
	disk.Messages = append(disk.Messages, contracts.Message{ID: "new", Role: "user"})
	disk.History = append(disk.History, model.Message{Role: "user", Text: "append"})
	check()
	disk.Messages = []contracts.Message{}
	disk.History = nil
	check()
}

func TestSessionEncodingCacheIsBoundedAndEvictsInactiveOwners(t *testing.T) {
	core := &Engine{}
	disk := sessionDisk{SessionID: "large", History: []model.Message{{Role: "user", Text: strings.Repeat("x", sessionEncodingLimit+1)}}}
	if _, err := core.marshalSessionRecord(disk); err != nil {
		t.Fatal(err)
	}
	if core.performance.encoding.sessions["large"].weight > sessionEncodingLimit {
		t.Fatal("oversized message escaped cache budget")
	}
	disk.History = make([]model.Message, sessionEncodingEntries+100)
	if _, err := core.marshalSessionRecord(disk); err != nil {
		t.Fatal(err)
	}
	if core.performance.encoding.sessions["large"].entries > sessionEncodingEntries {
		t.Fatal("tiny-message struct overhead escaped item budget")
	}
	for i := range sessionEncodingSlots + 1 {
		disk.SessionID = fmt.Sprint(i)
		disk.History = nil
		if _, err := core.marshalSessionRecord(disk); err != nil {
			t.Fatal(err)
		}
	}
	if len(core.performance.encoding.sessions) > sessionEncodingSlots || core.performance.encoding.sessions["large"] != nil {
		t.Fatal("inactive session encoding remained pinned")
	}
}
