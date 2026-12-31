package store

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/tree"
)

func BenchmarkSessionRecordProgressEncoding(b *testing.B) {
	core := &Repository{}
	disk := Record{SessionID: "bench", Messages: make([]contracts.Message, 1000), History: make([]model.Message, 1000)}
	text := strings.Repeat("retained history <json> ", 40)
	for i := range disk.Messages {
		disk.Messages[i] = contracts.Message{ID: fmt.Sprint(i), Role: "assistant", Blocks: []contracts.Block{{Kind: "text", Text: text}}}
		disk.History[i] = model.Message{Role: "assistant", Text: text}
	}
	disk.Context = model.CloneMessages(disk.History)
	var rev tree.Revision
	var err error
	b.ReportAllocs()
	for b.Loop() {
		// Progress mutates the current display message without changing the
		// previous completed exchanges, as with streaming model output.
		disk.Messages[len(disk.Messages)-1].Usage.InputTokens++
		_, rev, err = core.encodeSessionJournal(disk, rev, journalFork{}, "")
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSessionRecordRestore(b *testing.B) {
	for _, size := range []struct {
		name                              string
		files, lines, messages, textBytes int
	}{
		{"OneTurn", 0, 0, 2, 50},
		{"Chats", 0, 0, 256, 576},
		{"BigText", 0, 0, 1, 4 << 20},
		{"Small", 2, 48, 0, 0},
		{"KB384", 2, 3072, 0, 0},
		{"MB2", 2, 16800, 0, 0},
		{"MB8", 2, 65536, 0, 0},
		{"Single", 1, 65536, 0, 0},
		{"Several", 8, 16800, 0, 0},
	} {
		b.Run(size.name, func(b *testing.B) {
			record := Record{Session: contracts.Session{ID: "id", StorageRootID: "home"}, SessionID: "id", RootID: "home"}
			for i := range size.messages {
				text := strings.Repeat("x", size.textBytes) + fmt.Sprint(i)
				record.Messages = append(record.Messages, contracts.Message{
					ID: fmt.Sprint(i), SessionID: record.SessionID, Role: "assistant", Blocks: []contracts.Block{{Kind: "text", Text: text}},
				})
			}
			for i := range size.files {
				lines := make([]contracts.DiffLine, size.lines)
				for j := 0; j < len(lines); j += 2 {
					lines[j] = contracts.DiffLine{Kind: "addition", Text: "甲 & #", NewLine: j + 1}
					lines[j+1] = contracts.DiffLine{Kind: "deletion", Text: "b", OldLine: j + 2}
				}
				record.Changes = append(record.Changes, contracts.Change{
					ID: fmt.Sprint(i), Path: fmt.Sprint(i) + ".go", SessionID: record.SessionID,
					Hunks: []contracts.DiffHunk{{Header: "@@", Lines: lines}},
				})
			}
			input, err := (&Repository{}).marshalSessionRecord(record)
			if err != nil {
				b.Fatal(err)
			}
			b.SetBytes(int64(len(input)))
			b.ReportAllocs()
			for b.Loop() {
				var loaded Record
				if err := decodeSessionRecord(input, &loaded); err != nil {
					b.Fatal(err)
				}
				runtime.KeepAlive(loaded)
			}
		})
	}
}

func BenchmarkSessionRecordLoadedHeap(b *testing.B) {
	text := strings.Repeat("a", 8<<20)
	data, err := (&Repository{}).marshalSessionRecord(Record{
		Messages: []contracts.Message{{Role: "assistant", Blocks: []contracts.Block{{Kind: "text", Text: text}}}},
		History:  []model.Message{{Role: "assistant", Text: text}},
		Context:  []model.Message{{Role: "assistant", Text: text}},
	})
	if err != nil {
		b.Fatal(err)
	}
	var before, after runtime.MemStats
	// Drop the encoder's pooled buffer before measuring the decoded record.
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&before)
	var loaded Record
	for b.Loop() {
		loaded = Record{}
		if err := decodeSessionRecord(data, &loaded); err != nil {
			b.Fatal(err)
		}
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(data)
	runtime.KeepAlive(loaded)
	b.ReportMetric(float64(int64(after.HeapAlloc)-int64(before.HeapAlloc)), "retained-B")
}
