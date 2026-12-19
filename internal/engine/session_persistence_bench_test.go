package engine

import (
	"fmt"
	sessions "gcode/internal/session"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func benchmarkSessionPersistenceCore(b *testing.B, count int) *Engine {
	b.Helper()
	home := b.TempDir()
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = store.Close() })
	if err := os.MkdirAll(filepath.Join(store.Directory(), "sessions"), 0700); err != nil {
		b.Fatal(err)
	}
	core := &Engine{
		storage:        store,
		sessionRecords: make(map[string]string),
		transcripts:    make(sessions.Transcripts),
		state: contracts.Snapshot{
			SchemaVersion: contracts.SchemaVersion,
			Revision:      1,
			Messages:      make(map[string][]contracts.Message),
			ContextUsage:  make(map[string]contracts.ContextUsage),
		},
	}
	ids := make([]string, 0, count)
	fixtureText := strings.Repeat("x", 32<<10)
	for i := range count {
		id := fmt.Sprintf("%012d", i)
		if err := os.Mkdir(filepath.Join(store.Directory(), "sessions", id), 0700); err != nil {
			b.Fatal(err)
		}
		core.state.Sessions = append(core.state.Sessions, contracts.Session{
			ID: id, StorageRootID: store.ActiveRootID(), Title: "Conversation", DeviceID: "local",
		})
		core.state.Messages[id] = []contracts.Message{{
			ID: fmt.Sprintf("message-%012d", i), SessionID: id, Role: "user",
			Blocks: []contracts.Block{{ID: fmt.Sprintf("block-%012d", i), Kind: "text", Text: fixtureText}},
		}}
		core.transcripts[id] = &sessions.Transcript{}
		core.transcripts[id].History = []model.Message{{Role: "user", Text: fixtureText}}
		core.transcripts[id].Context = []model.Message{{Role: "user", Text: fixtureText}}
		ids = append(ids, id)
	}
	core.mu.Lock()
	err = core.persistLocked(ids...)
	core.mu.Unlock()
	if err != nil {
		b.Fatal(err)
	}
	return core
}

func BenchmarkPersistDirtySessionAmong100(b *testing.B) {
	core := benchmarkSessionPersistenceCore(b, 100)
	b.ReportAllocs()
	iteration := 0
	for b.Loop() {
		iteration++
		id := core.state.Sessions[0].ID
		core.mu.Lock()
		core.state.Sessions[0].Title = fmt.Sprintf("Conversation %d", iteration)
		err := core.persistLocked(id)
		core.mu.Unlock()
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSessionRollbackAmong100(b *testing.B) {
	core := benchmarkSessionPersistenceCore(b, 100)
	core.mu.Lock()
	core.evictIdleSessionsLocked()
	core.mu.Unlock()
	cmd := contracts.RemoveQueuedMessage{ID: "no-such-entry"}
	b.ReportAllocs()
	for b.Loop() {
		if err := cmd.Apply(b.Context(), core); err == nil {
			b.Fatal("expected a rejected queue mutation")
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
