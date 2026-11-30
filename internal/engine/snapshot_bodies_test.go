package engine

import (
	"context"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

// bodyState is a host state with one conversation that has one message: the
// shape a phone is looking at when it sends, and therefore the shape a frame
// must not quietly empty (docs/contracts.md, 帧折叠).
func bodyState() contracts.Snapshot {
	return contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s_1", Title: "one"}},
		Messages: map[string][]contracts.Message{
			"s_1": {{ID: "m_1", SessionID: "s_1", Role: "user", Blocks: []contracts.Block{{ID: "m_1-text", Kind: "text", Text: "hello"}}}},
		},
	}
}

// 没有会话 scope 的订阅者收不到正文：帧必须说“没带”，不能给出一个会被读成
// “所有会话都空了”的空 map。
func TestUnscopedSnapshotFrameDeclaresMissingBodies(t *testing.T) {
	unscoped := make(chan contracts.Event, 4)
	scoped := make(chan contracts.Event, 4)
	core := &Engine{
		state:       bodyState(),
		subs:        map[uint64]chan contracts.Event{1: unscoped, 2: scoped},
		subSessions: map[uint64][]string{2: {"s_1"}},
	}
	core.publishLocked(contracts.Event{Kind: "state.changed"})

	plain := <-unscoped
	if plain.Snapshot == nil {
		t.Fatalf("no snapshot frame: %+v", plain)
	}
	if !plain.MessagesUnchanged || len(plain.Snapshot.Messages) != 0 {
		t.Fatalf("an unscoped frame carried a body shape: unchanged=%v messages=%+v", plain.MessagesUnchanged, plain.Snapshot.Messages)
	}
	held := <-scoped
	if held.MessagesUnchanged {
		t.Fatal("a scoped frame declared its bodies missing")
	}
	if len(held.Snapshot.Messages["s_1"]) != 1 || held.Snapshot.Messages["s_1"][0].ID != "m_1" {
		t.Fatalf("a scoped frame lost the body it is authoritative for: %+v", held.Snapshot.Messages)
	}
}

// 慢消费者收到的是整份恢复快照：它重建每个集合，但仍然不带 scope 外的正文，
// 所以同样要声明“没带”。
func TestBackpressureRecoveryKeepsTheScopeRule(t *testing.T) {
	channel := make(chan contracts.Event, 1)
	core := &Engine{
		state: bodyState(),
		subs:  map[uint64]chan contracts.Event{1: channel},
	}
	core.publishLocked(contracts.Event{Kind: "state.changed"})
	core.publishLocked(contracts.Event{Kind: "state.changed"})
	recovery := <-channel
	if recovery.Kind != "snapshot" || recovery.Snapshot == nil {
		t.Fatalf("recovery frame = %+v", recovery)
	}
	if !recovery.MessagesUnchanged || len(recovery.Snapshot.Messages) != 0 {
		t.Fatalf("recovery carried a body shape: unchanged=%v messages=%+v", recovery.MessagesUnchanged, recovery.Snapshot.Messages)
	}
}

// 订阅的第一帧也是同一份投影：手机在收到它之前已经用外壳的尾部填过正文，
// 首帧说“没带”才不会把那些尾部一起抹掉。
func TestSubscriptionOpeningFrameDeclaresItsScope(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := core.Execute(ctx, contracts.Command{Kind: "session.create"}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(ctx)
	if err != nil || len(snapshot.Sessions) == 0 {
		t.Fatalf("snapshot = %+v, %v", snapshot.Sessions, err)
	}
	sessionID := snapshot.Sessions[0].ID

	unscoped, err := core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first := <-unscoped
	if !first.MessagesUnchanged || len(first.Snapshot.Messages) != 0 {
		t.Fatalf("unscoped opening frame: unchanged=%v messages=%+v", first.MessagesUnchanged, first.Snapshot.Messages)
	}
	scoped, err := core.Subscribe(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	scopedFirst := <-scoped
	if scopedFirst.MessagesUnchanged {
		t.Fatal("scoped opening frame declared its bodies missing")
	}
}
