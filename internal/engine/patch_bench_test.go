package engine

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/streamtext"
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

func BenchmarkApplyDelta(b *testing.B) {
	view, deltas := deltaBenchFixture()
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = applyDeltasToView(view, deltas)
	}
	b.StopTimer()
	deltaBenchSink = sink
}

func BenchmarkApplyDeltaBaseline(b *testing.B) {
	view, deltas := deltaBenchFixture()
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = applyDeltasToViewBaseline(view, deltas)
	}
	b.StopTimer()
	deltaBenchSink = sink
}

var deltaBenchSink string

func patchBenchCore(tb testing.TB) *Engine {
	tb.Helper()
	messages := []contracts.Message{}
	for i := 0; i < 12; i++ {
		messages = append(messages, contracts.Message{
			ID: fmt.Sprint("message-", i), SessionID: "session", Role: "user",
			Blocks: []contracts.Block{{ID: fmt.Sprint("block-", i), Kind: "text", Text: fmt.Sprint("turn body ", i)}},
		})
	}
	core := &Engine{
		sessionRecords: map[string]string{},
		loadedSessions: map[string]bool{"session": true},
		history:        map[string][]model.Message{},
		context:        map[string][]model.Message{},
		state: contracts.Snapshot{
			SchemaVersion: contracts.SchemaVersion,
			Revision:      1,
			Sessions:      []contracts.Session{{ID: "session", Title: "Bench conversation", CWD: "bench-workspace", ModelID: "bench/model"}},
			Messages:      map[string][]contracts.Message{"session": messages},
			Runs:          []contracts.Run{{ID: "run", SessionID: "session", Status: contracts.RunStatusCompleted}},
			Queue:         []contracts.QueuedMessage{{ID: "queued", SessionID: "session", Text: "next turn"}},
			ContextUsage:  map[string]contracts.ContextUsage{"session": {}},
			Models:        []contracts.Model{{ID: "bench/model", ProviderID: "bench", Label: "model"}},
			Providers:     []contracts.Provider{{ID: "bench", Name: "Bench", Enabled: true, Status: "ready"}},
			Settings:      contracts.DefaultSettings(),
		},
	}
	return core
}

func deltaBenchFixture() (*contracts.Snapshot, []contracts.Event) {
	var deltas []contracts.Event
	for i := 0; i < 1000; i++ {
		chunk := fmt.Sprintf("chunk-%d ", i)
		deltas = append(deltas, contracts.Event{
			Kind: "message.delta", SessionID: "session", MessageID: "streaming", BlockKind: "text", Text: chunk,
		})
	}
	view := &contracts.Snapshot{
		Revision: 1,
		Sessions: []contracts.Session{{ID: "session"}},
		Messages: map[string][]contracts.Message{"session": {
			{ID: "streaming", SessionID: "session", Role: "assistant", Streaming: true,
				Blocks: []contracts.Block{{ID: "block", Kind: "text"}}},
		}},
	}
	for i := 0; i < 12; i++ {
		view.Messages["session"] = append(view.Messages["session"], contracts.Message{
			ID: fmt.Sprint("history-", i), SessionID: "session", Role: "user",
			Blocks: []contracts.Block{{ID: fmt.Sprint("block-", i), Kind: "text", Text: "previous turn body"}},
		})
	}
	return view, deltas
}

func applyDeltasToView(view *contracts.Snapshot, deltas []contracts.Event) string {
	messages := slices.Clone(view.Messages["session"])
	last := len(messages) - 1
	messages[last].Blocks = slices.Clone(messages[last].Blocks)
	var buffer streamtext.Buffer
	for _, delta := range deltas {
		messages[last].Blocks[0].Text = buffer.Append(messages[last].Blocks[0].Text, delta.Text)
	}
	view.Messages["session"] = messages
	return messages[last].Blocks[0].Text
}

func applyDeltasToViewBaseline(view *contracts.Snapshot, deltas []contracts.Event) string {
	var stream streamtext.Buffer
	s := *view
	source := s.Messages
	s.Messages = make(map[string][]contracts.Message, len(source))
	for id, messages := range source {
		s.Messages[id] = messages
	}
	for _, delta := range deltas {
		before := s.Messages["session"]
		messages := slices.Clone(before)
		for i := range messages {
			if messages[i].ID != delta.MessageID {
				continue
			}
			messages[i].Blocks = slices.Clone(messages[i].Blocks)
			index := slices.IndexFunc(messages[i].Blocks, func(block contracts.Block) bool { return block.Kind == delta.BlockKind })
			messages[i].Blocks[index].Text = stream.Append(messages[i].Blocks[index].Text, delta.Text)
		}
		s.Messages["session"] = messages
		s.Revision = delta.Revision
	}
	*view = s
	return s.Messages["session"][len(s.Messages["session"])-1].Blocks[0].Text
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

func TestApplyDeltaKeepsTheBaselineCost(t *testing.T) {
	view, deltas := deltaBenchFixture()
	fast := testing.AllocsPerRun(20, func() { deltaBenchSink = applyDeltasToView(view, deltas) })
	view, deltas = deltaBenchFixture()
	baseline := testing.AllocsPerRun(20, func() { deltaBenchSink = applyDeltasToViewBaseline(view, deltas) })
	t.Logf("G2: delta fast path %.0f allocs per 1,000 deltas, baseline %.0f (%.2f×)",
		fast, baseline, fast/max(baseline, 1))
	if fast > baseline*1.1 {
		t.Fatalf("G2: delta path allocates %.0f per 1,000 deltas, baseline is %.0f", fast, baseline)
	}
}
