package engine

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
	core := &Engine{}
	disk := sessionDisk{SessionID: "bench", Messages: make([]contracts.Message, 1000), History: make([]model.Message, 1000)}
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

func BenchmarkSessionRecordLargeCommit(b *testing.B) {
	core := benchmarkSessionPersistenceCore(b, 1)
	id := core.state.Sessions[0].ID
	text := strings.Repeat("a", 8<<20)
	core.state.Messages[id][0].Blocks[0].Text = text
	core.transcripts[id].History[0].Text = text
	core.transcripts[id].Context[0].Text = text
	b.ReportAllocs()
	for b.Loop() {
		core.mu.Lock()
		core.state.Messages[id][0].Usage.InputTokens++
		err := core.persistLocked(id)
		core.mu.Unlock()
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSessionRecordLoadedHeap(b *testing.B) {
	text := strings.Repeat("a", 8<<20)
	data, err := (&Engine{}).marshalSessionRecord(sessionDisk{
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
	var loaded sessionDisk
	for b.Loop() {
		loaded = sessionDisk{}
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
