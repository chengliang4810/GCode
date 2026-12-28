package host

import (
	"context"
	"fmt"
	sessions "gcode/internal/session"
	sessionstore "gcode/internal/session/store"
	"runtime"
	"testing"

	"gcode/internal/contracts"
)

func BenchmarkPublishSections(b *testing.B) {
	core := patchBenchCore(b)
	ctx, cancel := context.WithCancel(b.Context())
	defer cancel()
	events, err := core.Subscribe(ctx)
	if err != nil {
		b.Fatal(err)
	}
	go func() {
		for range events {
		}
	}()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.mu.Lock()
		core.publishLocked(contracts.Event{Kind: "run.finished"})
		core.mu.Unlock()
	}
	b.StopTimer()
}

func patchBenchCore(tb testing.TB) *Host {
	tb.Helper()
	messages := []contracts.Message{}
	for i := 0; i < 12; i++ {
		messages = append(messages, contracts.Message{
			ID: fmt.Sprint("message-", i), SessionID: "session", Role: "user",
			Blocks: []contracts.Block{{ID: fmt.Sprint("block-", i), Kind: "text", Text: fmt.Sprint("turn body ", i)}},
		})
	}
	core := &Host{background: tb.Context(),
		journal: sessionstore.Repository{Transcripts: sessions.Transcripts{"session": {}}},
		state: contracts.Snapshot{
			Revision:     1,
			Sessions:     []contracts.Session{{ID: "session", Title: "Bench conversation", CWD: "bench-workspace", ModelID: "bench/model"}},
			Messages:     map[string][]contracts.Message{"session": messages},
			Runs:         []contracts.Run{{ID: "run", SessionID: "session", Status: contracts.RunStatusCompleted}},
			Queue:        []contracts.QueuedMessage{{ID: "queued", SessionID: "session", Text: "next turn"}},
			ContextUsage: map[string]contracts.ContextUsage{"session": {}},
			Models:       []contracts.Model{{ID: "bench/model", ProviderID: "bench", Label: "model"}},
			Providers:    []contracts.Provider{{ID: "bench", Name: "Bench", Enabled: true, Status: "ready"}},
			Settings:     contracts.DefaultSettings(),
		},
	}
	return core
}

func TestPublishPatchAllocationIsWithinTheGate(t *testing.T) {
	core := patchBenchCore(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events, err := core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for range events {
		}
	}()
	const iterations = 200
	allocate := func() uint64 {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		for i := 0; i < iterations; i++ {
			core.mu.Lock()
			core.publishLocked(contracts.Event{Kind: "run.finished"})
			core.mu.Unlock()
		}
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}
	bytes := allocate()
	perEvent := bytes / iterations
	t.Logf("G1: %d B allocated per metadata event over %d events", perEvent, iterations)
	if perEvent > 8<<10 {
		t.Fatalf("G1: %d B per metadata event is over the 8 KiB gate", perEvent)
	}
}
