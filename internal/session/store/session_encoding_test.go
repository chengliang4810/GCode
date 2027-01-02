package store

import (
	"bytes"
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
	"gcode/internal/session/tree"
)

func (e *Repository) marshalSessionRecord(disk Record) ([]byte, error) {
	batch, _, err := e.encodeSessionJournal(disk, tree.Revision{}, journalFork{}, "")
	if err != nil {
		return nil, err
	}
	var data bytes.Buffer
	err = batch.Write(&data)
	return data.Bytes(), err
}

func decodeSessionRecord(data []byte, disk *Record) error {
	header, _, _ := bytes.Cut(data, []byte{'\n'})
	var root tree.Header
	if err := json.Unmarshal(header, &root); err != nil {
		return err
	}
	doc, err := tree.Parse(data, root.ID, root.RootID)
	if err != nil {
		return err
	}
	*disk, _, err = RestoreJournal(doc, doc.Head())
	return err
}

func TestSessionRecordLargeRows(t *testing.T) {
	text := strings.Repeat("消息\n", 1<<18)
	disk := Record{
		SessionID: "id", Session: contracts.Session{ID: "id"},
		Changes: []contracts.Change{
			{ID: "one", Additions: 1, Hunks: []contracts.DiffHunk{{Lines: []contracts.DiffLine{{Kind: "addition", Text: text}}}}},
			{ID: "two", Deletions: 1, Hunks: []contracts.DiffHunk{{Lines: []contracts.DiffLine{{Kind: "deletion", Text: text + "!"}}}}},
			{ID: "tail", Hunks: []contracts.DiffHunk{}},
		},
		Queue: []contracts.QueuedMessage{},
	}
	raw, err := (&Repository{}).marshalSessionRecord(disk)
	if err != nil {
		t.Fatal(err)
	}
	var got Record
	if err := decodeSessionRecord(raw, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Changes, disk.Changes) || got.Queue == nil || got.Messages != nil {
		t.Fatal("large rows, empty queue or nil messages changed on restore")
	}

	first := bytes.Replace(raw, []byte(`"additions":1`), []byte(`"additions":false`), 1)
	invalidSecond := func(data []byte) []byte {
		return bytes.Replace(data, []byte(`"deletions":1`), []byte(`"deletions":[]`), 1)
	}
	for _, tc := range []struct {
		name  string
		data  []byte
		field string
	}{
		{"first", first, "additions"},
		{"second", invalidSecond(raw), "deletions"},
		{"both", invalidSecond(first), "additions"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var partial Record
			err := decodeSessionRecord(tc.data, &partial)
			if err == nil || !strings.Contains(err.Error(), tc.field) || !reflect.DeepEqual(partial, Record{}) {
				t.Fatalf("expected no record and the first invalid field %s, got session %q with error %v", tc.field, partial.SessionID, err)
			}
		})
	}
}

func TestSessionRecordStreamingPreservesUncachedTail(t *testing.T) {
	core := &Repository{}
	base := strings.Repeat("large\n<text>", 4096)
	other := base[:len(base)-1] + "!"
	disk := Record{
		SessionID: "conversation", Session: contracts.Session{ID: "conversation"},
		Messages: []contracts.Message{
			{Blocks: []contracts.Block{{Kind: "text", Text: base}}},
			{Blocks: []contracts.Block{{Kind: "tool", Tool: &contracts.ToolCall{Args: other, Output: base}}}},
			{Blocks: []contracts.Block{{Kind: "text", Text: other}}},
		},
		History: []model.Message{{Text: base, SourceText: other, Calls: []model.Call{{Arguments: other}}}},
		Context: []model.Message{{Reasoning: base, Text: other}},
	}
	core.recordEncoding(disk.SessionID).entries = sessionEncodingEntries
	batch, _, err := core.encodeSessionJournal(disk, tree.Revision{}, journalFork{}, "")
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	if err := batch.Write(&body); err != nil {
		t.Fatal(err)
	}
	var restored Record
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
			disk := Record{History: []model.Message{{Role: "user", Text: strings.Repeat("x", size)}}}
			batch, _, err := (&Repository{}).encodeSessionJournal(disk, tree.Revision{}, journalFork{}, "")
			if err != nil {
				t.Fatal(err)
			}
			r, w := io.Pipe()
			r.Close()
			defer w.Close()
			if err := batch.Write(w); !errors.Is(err, io.ErrClosedPipe) {
				t.Fatalf("write error = %v", err)
			}
		})
	}
}

func TestSessionEncodingRetriesAgainstCommittedRevision(t *testing.T) {
	repo := &Repository{}
	record := Record{
		SessionID: "s", Session: contracts.Session{ID: "s"},
		Messages: []contracts.Message{{ID: "a", Role: "assistant", Blocks: []contracts.Block{{Kind: "text", Text: strings.Repeat("x", 8192)}}}},
		History:  []model.Message{{Role: "assistant", ReplyID: "a", Text: "initial"}},
	}
	var journal bytes.Buffer
	first, committed, err := repo.encodeSessionJournal(record, tree.Revision{}, journalFork{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Write(&journal); err != nil {
		t.Fatal(err)
	}
	record.Messages[0].Blocks[0].Text += "updated"
	record.History[0].Text = "updated"
	failed, _, err := repo.encodeSessionJournal(record, committed, journalFork{}, "")
	if err != nil {
		t.Fatal(err)
	}
	r, w := io.Pipe()
	r.Close()
	defer w.Close()
	if err := failed.Write(w); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("failed write returned %v", err)
	}
	retry, saved, err := repo.encodeSessionJournal(record, committed, journalFork{}, "")
	if err != nil || !retry.Changed() {
		t.Fatalf("lost a pending update on retry: %v", err)
	}
	if err := retry.Write(&journal); err != nil {
		t.Fatal(err)
	}
	var restored Record
	if err := decodeSessionRecord(journal.Bytes(), &restored); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(restored, record) {
		t.Fatal("retry did not restore the current display and execution history")
	}
	unchanged, _, err := repo.encodeSessionJournal(record, saved, journalFork{}, "")
	if err != nil || unchanged.Changed() {
		t.Fatalf("duplicate entries after successful retry: %v", err)
	}
}

func TestSessionEncodingPersistsClippedAnnotation(t *testing.T) {
	var repo Repository
	annotation := contracts.Annotation{Text: strings.Repeat("x", 244), Path: []string{"main", "article"}}
	record := Record{
		SessionID: "s", Session: contracts.Session{ID: "s"},
		Messages: []contracts.Message{{ID: "m", Role: "user", Blocks: []contracts.Block{{Kind: "annotation", Annotation: &annotation}}}},
	}
	var journal bytes.Buffer
	var prior tree.Revision
	save := func() {
		t.Helper()
		batch, next, err := repo.encodeSessionJournal(record, prior, journalFork{}, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := batch.Write(&journal); err != nil {
			t.Fatal(err)
		}
		prior = next
		var got Record
		if err := decodeSessionRecord(journal.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Messages, record.Messages) {
			t.Fatalf("restored annotation differs from the submitted value, changed=%v", batch.Changed())
		}
	}
	save()
	annotation = annotation.Bounded()
	save()
	annotation.Path[1] = "aside"
	save()
}

func TestSessionEncodingMatchesCurrentRecordAcrossMutations(t *testing.T) {
	core := &Repository{}
	now := time.Now()
	disk := Record{SessionID: "session", RootID: "root", Session: contracts.Session{ID: "session", StorageRootID: "root"},
		Messages: []contracts.Message{{ID: "message", CreatedAt: now, Blocks: []contracts.Block{{Kind: "tool", Tool: &contracts.ToolCall{ID: "tool", Output: "original", FinishedAt: &now, Diff: &contracts.Change{NewContent: "first", Hunks: []contracts.DiffHunk{{Lines: []contracts.DiffLine{{Text: "line"}}}}}}}}}},
		History:  []model.Message{{Role: "assistant", ReplyID: "message", Text: "history", Calls: []model.Call{{ID: "call", Arguments: `{"n":1}`}}}},
		Changes:  []contracts.Change{{Path: "large.txt", Status: "deleted", ContentUnavailable: true}},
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
		var restored Record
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
	disk.Changes[0].ContentUnavailable = false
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
		{Role: "assistant", Calls: []model.Call{{ID: "1", Name: "read", Arguments: "a"}, {ID: "2", Name: "read", Arguments: "b"}}, Continuation: &continuation},
		{Role: "tool", CallID: "1", Images: []model.Image{{MIME: "image/png", BlobSHA256: strings.Repeat("a", 64), BlobSize: 8}}},
		{Role: "tool", CallID: "2", InputIDs: []string{"user"}},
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
		{"compacted", func(v []model.Message) []model.Message {
			return []model.Message{{Role: "user", Text: "摘要", Summary: true}, v[2]}
		}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := Record{History: history, Context: tt.change(model.CloneMessages(history))}
			raw, err := (&Repository{}).marshalSessionRecord(d)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := tree.Parse(raw, d.SessionID, d.RootID)
			if err != nil {
				t.Fatal(err)
			}
			fields, _, err := doc.Project(doc.Head())
			if err != nil {
				t.Fatal(err)
			}
			var tail int
			if err := json.Unmarshal(fields["history_tail"][0], &tail); err != nil {
				t.Fatal(err)
			}
			if (len(fields["context"]) == 0) != tt.shared || (tail == len(history)) != tt.shared || tail+len(fields["context"]) != len(d.Context) {
				t.Fatal("wrong on-disk context representation")
			}
			var restored Record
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
	core := &Repository{}
	disk := Record{SessionID: "large", History: []model.Message{{Role: "user", Text: strings.Repeat("x", sessionEncodingLimit+1)}}}
	if _, err := core.marshalSessionRecord(disk); err != nil {
		t.Fatal(err)
	}
	if core.encoding.sessions["large"].weight > sessionEncodingLimit {
		t.Fatal("oversized message escaped cache budget")
	}
	disk.History = make([]model.Message, sessionEncodingEntries+100)
	if _, err := core.marshalSessionRecord(disk); err != nil {
		t.Fatal(err)
	}
	if core.encoding.sessions["large"].entries > sessionEncodingEntries {
		t.Fatal("tiny-message struct overhead escaped item budget")
	}
	for i := range CacheCapacity + 1 {
		disk.SessionID = fmt.Sprint(i)
		disk.History = nil
		if _, err := core.marshalSessionRecord(disk); err != nil {
			t.Fatal(err)
		}
	}
	if len(core.encoding.sessions) > CacheCapacity || core.encoding.sessions["large"] != nil {
		t.Fatal("inactive session encoding remained pinned")
	}
}
