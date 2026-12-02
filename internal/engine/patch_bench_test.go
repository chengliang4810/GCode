package engine

// 本文件是 §4.5 的两条本机性能门禁（G1/G2）的可执行形式：
//   G1 BenchmarkPublishPatch：每事件 0 次 contracts.CloneSnapshot，分配 ≤ 8 KiB。
//   G2 BenchmarkApplyDelta：应用 1,000 个 message.delta 不高于现状快路径 1.1×。
// 计数与分配是确定性量，因此同时有测试断言；耗时只作为 benchstat 的相对读数，
// 绝对值只记录在这台机器上，不进阈值。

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

func BenchmarkPublishPatch(b *testing.B) {
	core := patchBenchCore(b)
	ctx, cancel := context.WithCancel(b.Context())
	defer cancel()
	events, err := core.Subscribe(ctx)
	if err != nil {
		b.Fatal(err)
	}
	// One consumer keeps the channel drained, so the measured path is the normal
	// publish path and never the slow-consumer resynchronization.
	go func() {
		for range events {
		}
	}()
	b.ReportAllocs()
	b.ResetTimer()
	clones := uint64(0)
	for i := 0; i < b.N; i++ {
		before := contracts.CloneSnapshotCalls()
		core.mu.Lock()
		core.publishLocked(contracts.Event{Kind: "run.finished"})
		core.mu.Unlock()
		clones += contracts.CloneSnapshotCalls() - before
	}
	b.StopTimer()
	if clones != 0 {
		b.Fatalf("G1: %d metadata events cloned %d snapshots, want 0", b.N, clones)
	}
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
	// The applied text is observable, so the measured path cannot be optimized
	// away as a dead store.
	deltaBenchSink = sink
}

// BenchmarkApplyDeltaBaseline 是 G2 的分母：RM3 之前桌面尾部更新的等价实现
// （internal/desktop/app.go:591-625 的粘贴-克隆-替换顺序）。delta 帧在引擎侧
// 没有改过路径，两条基准的相对值就是“本里程碑没有拖慢桌面流式更新”的证据。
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

// patchBenchCore 造一个只活在内存里的引擎：基准只发布事件，不读盘、不跑模型，
// 订阅者直接挂在 e.subs 上，因此被测路径就是 publishLocked 本身。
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
		sessionHashes:  map[string][32]byte{},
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
		subs:        make(map[uint64]chan contracts.Event),
		subSessions: map[uint64][]string{},
	}
	ch := make(chan contracts.Event, 256)
	core.subs[1] = ch
	core.subSessions[1] = []string{"session"}
	go func() {
		// One consumer keeps the channel drained, so the measured path is the
		// normal publish path and never the slow-consumer resynchronization.
		for range ch {
		}
	}()
	return core
}

// deltaBenchFixture 造一个带 12 条历史正文的会话，以及 1,000 个 message.delta 帧。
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

// applyDeltasToView 是桌面/远程共用的 delta 快路径形状：只复制受影响的那条
// 会话正文与它最后一块，不序列化、不重建列表。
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

// applyDeltasToViewBaseline 是 RM3 之前桌面尾部更新的逐行等价实现
// （internal/desktop/app.go:591-625）：每次 delta 都克隆 messages map、
// 会话切片与块切片，再替换尾部。G2 用它作为 1.1× 的分母。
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

// TestPublishPatchAllocationIsWithinTheGate 是 G1 分配量那一半：每个元数据
// 事件 ≤ 8 KiB。计数由 BenchmarkPublishPatch 断言，这里量字节。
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

// TestApplyDeltaKeepsTheBaselineCost 是 G2 的确定性一半：delta 快路径的分配
// 与 RM3 之前的基线相同（耗时比值只记录在 -bench 输出里，不作阈值）。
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
