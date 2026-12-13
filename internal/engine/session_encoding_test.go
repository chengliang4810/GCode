package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func (e *Engine) marshalSessionRecord(disk sessionDisk) ([]byte, error) {
	parts, err := e.encodeSessionRecord(disk)
	return bytes.Join(parts, nil), err
}

func TestSessionRecordStreamingPreservesUncachedTail(t *testing.T) {
	core := &Engine{}
	base := strings.Repeat("large\n<text>", 4096)
	other := base[:len(base)-1] + "!"
	disk := sessionDisk{
		SessionID: "conversation",
		Messages: []contracts.Message{
			{Blocks: []contracts.Block{{Kind: "text", Text: base}}},
			{Blocks: []contracts.Block{{Kind: "tool", Tool: &contracts.ToolCall{Args: other, Output: base}}}},
			{Blocks: []contracts.Block{{Kind: "text", Text: other}}},
		},
		History: []model.Message{{Text: base, SourceText: other, Calls: []model.Call{{Arguments: other}}}},
		Context: []model.Message{{Reasoning: base, Text: other}},
	}
	core.recordEncoding(disk.SessionID).entries = sessionEncodingEntries
	parts, err := core.encodeSessionRecord(disk)
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	if err := parts.write(&body); err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(body.Bytes()) != parts.checksum() {
		t.Fatal("record bytes differ from the committed checksum")
	}
	var restored sessionDisk
	if err := decodeSessionRecord(body.Bytes(), &restored); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(restored, disk) {
		t.Fatal("truncated or merged distinct message data")
	}
	restored.Messages[1].Blocks[0].Tool.Args = "edited"
	if restored.History[0].Calls[0].Arguments != other {
		t.Fatal("display mutations changed the model history")
	}
}

func TestSessionRecordWritePropagatesErrors(t *testing.T) {
	for _, size := range []int{1, 64 << 10} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			parts := sessionRecord{make([]byte, size)}
			r, w := io.Pipe()
			r.Close()
			defer w.Close()
			if err := parts.write(w); !errors.Is(err, io.ErrClosedPipe) {
				t.Fatalf("write error = %v", err)
			}
		})
	}
}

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
		var restored sessionDisk
		if err := decodeSessionRecord(got, &restored); err != nil {
			t.Fatal(err)
		}
		actual, err := json.Marshal(restored)
		if err != nil || !bytes.Equal(actual, want) {
			t.Fatalf("cached encoding changed record semantics:\ngot %s\nwant %s", actual, want)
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

func TestSessionEncodingSharesOnlyIdenticalExecutionViews(t *testing.T) {
	var continuation model.Continuation
	if err := json.Unmarshal([]byte(`{"scope":"test","data":{"signature":"preserve" }}`), &continuation); err != nil {
		t.Fatal(err)
	}
	history := []model.Message{
		{Role: "assistant", Calls: []model.Call{{ID: "1", Name: "Read", Arguments: "a"}, {ID: "2", Name: "Read", Arguments: "b"}}, Continuation: &continuation},
		{Role: "tool", CallID: "1", Images: []model.Image{{MIME: "image/png", BlobSHA256: strings.Repeat("a", 64), BlobSize: 8}}},
		{Role: "tool", CallID: "2", ContextRef: "m2", InputIDs: []string{"user"}},
	}
	for _, tt := range []struct {
		name   string
		change func([]model.Message) []model.Message
		shared bool
	}{
		{"equal", func(v []model.Message) []model.Message { return v }, true},
		{"calls reordered", func(v []model.Message) []model.Message {
			v[0].Calls[0], v[0].Calls[1] = v[0].Calls[1], v[0].Calls[0]
			return v
		}, false},
		{"continuation removed", func(v []model.Message) []model.Message { v[0].Continuation = nil; return v }, false},
		{"different image", func(v []model.Message) []model.Message { v[1].Images[0].BlobSHA256 = strings.Repeat("b", 64); return v }, false},
		{"changed host reference", func(v []model.Message) []model.Message { v[2].ContextRef = "m3"; return v }, false},
		{"compacted", func(v []model.Message) []model.Message {
			return []model.Message{{Role: "user", Text: "摘要", Summary: true}, v[2]}
		}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := sessionDisk{History: history, Context: tt.change(model.CloneMessages(history))}
			raw, err := (&Engine{}).marshalSessionRecord(d)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			if (fields["context"] == nil) != tt.shared || (string(fields["contextFromHistory"]) == "true") != tt.shared {
				t.Fatal("wrong on-disk context representation")
			}
			var restored sessionDisk
			if err := decodeSessionRecord(raw, &restored); err != nil {
				t.Fatal(err)
			}
			for _, pair := range [][2][]model.Message{{history, restored.History}, {d.Context, restored.Context}} {
				a, _ := json.Marshal(pair[0])
				b, _ := json.Marshal(pair[1])
				if !bytes.Equal(a, b) {
					t.Fatal("model input changed on reopen")
				}
			}
			if tt.shared {
				restored.Context[0].Calls[0].ID = "changed"
				restored.Context[1].Images[0].Width++
				restored.Context[2].InputIDs[0] = "different"
				if reflect.DeepEqual(restored.Context[0].Calls, restored.History[0].Calls) || restored.History[1].Images[0].Width != 0 || restored.History[2].InputIDs[0] != "user" {
					t.Fatal("loaded context aliases mutable execution history")
				}
			}
		})
	}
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
