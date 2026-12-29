package remote

// 条目级 ops 的端到端传输用例：宿主发出的 ops 帧经 SSE 原样到达客户端，客户端用
// wire.ApplyPatch 把它落到本地镜像上。契约语义（upsert 覆盖保位、新 id 按
// position 插入、"head" 插首位、"index:<n>" 插第 n 位、remove 缺失不报错、messages
// 的 upsertMessage/removeMessage）在 internal/contracts 有单元测试，这里证明的是
// “线形状经过传输层不丢字段、客户端应用器与宿主共用同一个实现”。

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/remote/wire"
)

func TestRemoteSessionOrderMatchesHostAcrossGroupsAndProject(t *testing.T) {
	h := newCommandHost(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if err := h.core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	if err := h.core.CreateGroup(ctx, contracts.CreateGroup{Text: "Review"}); err != nil {
		t.Fatal(err)
	}
	base, err := h.core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for range 4 {
		if err := h.core.CreateSession(ctx, contracts.CreateSession{ProjectID: base.Projects[0].ID}); err != nil {
			t.Fatal(err)
		}
	}
	events, err := h.client.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	next := streamEvents(t, events)
	first := next()
	if first.Snapshot == nil {
		t.Fatal("missing snapshot")
	}
	source, target := first.Snapshot.Sessions[1].ID, first.Snapshot.Sessions[0].ID
	for i, move := range []contracts.Operation{
		contracts.ReorderSession{Reorder: &contracts.ReorderInput{SourceID: source, GroupID: base.SessionGroups[0].ID}},
		contracts.ReorderSession{Reorder: &contracts.ReorderInput{SourceID: source, TargetID: target, After: true}},
		contracts.ReorderProjectSession{Reorder: &contracts.ReorderInput{SourceID: source, TargetID: target}},
	} {
		if err := move.Apply(ctx, h.client); err != nil {
			t.Fatal(err)
		}
		event := next()
		for event.Kind != contracts.EventSessionsReordered {
			if event.Error != "" {
				t.Fatalf("stream: %s", event.Error)
			}
			event = next()
		}
		p, ok := event.Update.(*wire.PatchSet)
		if !ok {
			t.Fatalf("move %d (%T) arrived as %T", i, move, event.Update)
		}
		if len(p.Domains) != 0 || len(p.Ops) != 1 || p.Ops[0].Op != wire.PatchOpSessionOrder {
			t.Fatalf("move %d (%T) got %d domains and %d ops", i, move, len(p.Domains), len(p.Ops))
		}
		after, err := h.core.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		expected, _ := wire.DomainValue(after, contracts.DomainSessions)
		got, _ := wire.DomainValue(h.client.LocalSnapshot(), contracts.DomainSessions)
		if !bytes.Equal(expected, got) {
			t.Fatalf("%T changed the remote view differently from the host", move)
		}
	}
}

func TestPatchStreamCarriesEntryLevelOps(t *testing.T) {
	t.Parallel()
	inputs, host, token := patchStreamServer(t)
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	snapshot := contracts.Snapshot{
		Revision: 5,
		Sessions: []contracts.Session{{ID: "s1", Title: "Original"}, {ID: "s2", Title: "Removed"}},
		Messages: map[string][]contracts.Message{"s1": {{ID: "m1", SessionID: "s1", Role: "user"}}},
	}
	events, stream := subscribeStream(t, client, inputs,
		contracts.Event{Kind: "snapshot", Sequence: 1, Revision: 5, Snapshot: &snapshot})
	next := streamEvents(t, events)
	if event := next(); event.Snapshot == nil {
		t.Fatalf("first frame = %+v", event)
	}

	updated, err := json.Marshal(contracts.Session{ID: "s1", Title: "Renamed"})
	if err != nil {
		t.Fatal(err)
	}
	additional, err := json.Marshal(contracts.Session{ID: "s3", Title: "Appended"})
	if err != nil {
		t.Fatal(err)
	}
	// 同一帧：先整域（这里只点名 sessionGroups，避免与 ops 争同一区段），再按顺序
	// 应用 ops。帧形状就是协议页写的那一条，字段名与顺序都不许改。
	groups, err := json.Marshal([]contracts.SessionGroup{{ID: "g1", Title: "Group"}})
	if err != nil {
		t.Fatal(err)
	}
	frame := contracts.Event{Kind: "session.edited", Sequence: 2, Revision: 6, Update: &wire.PatchSet{
		Revision: 6, Sequence: 2, Base: 5,
		Domains: []wire.DomainPatch{{Domain: contracts.DomainSessionGroups, Value: groups}},
		Ops: []wire.PatchOp{
			{Domain: contracts.DomainSessions, Op: wire.PatchOpUpsert, ID: "s1", Value: updated},
			{Domain: contracts.DomainSessions, Op: wire.PatchOpUpsert, ID: "s3", Value: additional},
			{Domain: contracts.DomainSessions, Op: wire.PatchOpRemove, ID: "s2"},
		},
	}}
	stream <- frame
	delivered := next()
	if delivered.Update.(*wire.PatchSet) == nil || len(delivered.Update.(*wire.PatchSet).Ops) != 3 {
		t.Fatalf("the ops frame lost its entries in transit: %+v", delivered.Update.(*wire.PatchSet))
	}
	// 线形状：upsert 是 {domain,op,id,value}，remove 不带 value。
	payload, err := json.Marshal(delivered.Update.(*wire.PatchSet))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"domain":"sessions","op":"upsert","id":"s1","value":`,
		`{"domain":"sessions","op":"remove","id":"s2"}`,
	} {
		if !strings.Contains(string(payload), want) {
			t.Fatalf("the ops frame is not the agreed shape, missing %s: %s", want, payload)
		}
	}
	state := client.LocalSnapshot()
	if state.Revision != 6 || len(state.Sessions) != 2 {
		t.Fatalf("mirror = rev %d %+v", state.Revision, state.Sessions)
	}
	if state.Sessions[0].ID != "s1" || state.Sessions[0].Title != "Renamed" {
		t.Fatalf("in-place upsert did not hold its position: %+v", state.Sessions)
	}
	if state.Sessions[1].ID != "s3" || state.Sessions[1].Title != "Appended" {
		t.Fatalf("a new id must append to the tail: %+v", state.Sessions)
	}
	if len(state.SessionGroups) != 1 || state.SessionGroups[0].ID != "g1" {
		t.Fatalf("the whole section of the same frame was not applied first: %+v", state.SessionGroups)
	}
	// 同一帧重放（断线续接的形状）：remove 的 id 已经不在镜像里，计为 no-op，
	// 不是错误，也不中断流。
	replay := frame
	replay.Kind = "connection.replay"
	stream <- replay
	if event := next(); event.Kind != "connection.replay" || event.Error != "" {
		t.Fatalf("a replayed ops frame was reported as a failure: %+v", event)
	}
	if state := client.LocalSnapshot(); len(state.Sessions) != 2 {
		t.Fatalf("a replayed ops frame changed the mirror: %+v", state.Sessions)
	}

	// 消息 map：upsertMessage 覆盖同 id、追加新 id；removeMessage 删除，缺失不报错。
	message, err := json.Marshal(contracts.Message{ID: "m1", SessionID: "s1", Role: "user",
		Blocks: []contracts.Block{{ID: "b1", Kind: "text", Text: "edited"}}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := json.Marshal(contracts.Message{ID: "m2", SessionID: "s1", Role: "assistant",
		Blocks: []contracts.Block{{ID: "b2", Kind: "text", Text: "reply"}}})
	if err != nil {
		t.Fatal(err)
	}
	stream <- contracts.Event{Kind: "run.finished", Sequence: 3, Revision: 7, Update: &wire.PatchSet{
		Revision: 7, Sequence: 3, Base: 6,
		Ops: []wire.PatchOp{
			{Domain: contracts.DomainMessages, Op: wire.PatchOpUpsertMessage, SessionID: "s1", ID: "m1", Value: message},
			{Domain: contracts.DomainMessages, Op: wire.PatchOpUpsertMessage, SessionID: "s1", ID: "m2", Value: second},
			{Domain: contracts.DomainMessages, Op: wire.PatchOpRemoveMessage, SessionID: "s1", ID: "gone"},
		},
	}}
	if event := next(); event.Update == nil || event.Update.(*wire.PatchSet).Revision != 7 {
		t.Fatalf("the message ops frame = %+v", event)
	}
	state = client.LocalSnapshot()
	if len(state.Messages["s1"]) != 2 || state.Messages["s1"][0].ID != "m1" || state.Messages["s1"][1].ID != "m2" {
		t.Fatalf("message ops did not land: %+v", state.Messages["s1"])
	}
	if text := state.Messages["s1"][0].Blocks[0].Text; text != "edited" {
		t.Fatalf("upsertMessage did not overwrite in place: %q", text)
	}

	// 位置语义：宿主新建会话时把行插在列表首位，帧里就写
	// position:"head"。线上形状是 {domain,op,id,position,value}，客户端应用之后新行
	// 必须在首位——移动端按快照顺序渲染，顺序错了整张列表就错。
	created, err := json.Marshal(contracts.Session{ID: "s0", Title: "New conversation"})
	if err != nil {
		t.Fatal(err)
	}
	headFrame := contracts.Event{Kind: "session.created", Sequence: 4, Revision: 8, SessionID: "s0",
		Update: &wire.PatchSet{
			Revision: 8, Sequence: 4, Base: 7,
			Ops: []wire.PatchOp{{
				Domain: contracts.DomainSessions, Op: wire.PatchOpUpsert,
				ID: "s0", Position: wire.PatchPositionHead, Value: created,
			}},
		}}
	stream <- headFrame
	delivered = next()
	if delivered.Update.(*wire.PatchSet) == nil || len(delivered.Update.(*wire.PatchSet).Ops) != 1 ||
		delivered.Update.(*wire.PatchSet).Ops[0].Position != wire.PatchPositionHead {
		t.Fatalf("the head-position op lost its field in transit: %+v", delivered.Update.(*wire.PatchSet))
	}
	payload, err = json.Marshal(delivered.Update.(*wire.PatchSet))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payload), `"id":"s0","position":"head","value":`) {
		t.Fatalf("the head-position op is not the agreed shape: %s", payload)
	}
	state = client.LocalSnapshot()
	if len(state.Sessions) != 3 || state.Sessions[0].ID != "s0" ||
		state.Sessions[1].ID != "s1" || state.Sessions[2].ID != "s3" {
		t.Fatalf("position head did not insert at the front: %+v", state.Sessions)
	}
	// 重放同一帧（断线续接的形状）：s0 已经在列表里，位置声明不能把它再插一条。
	replayed := headFrame
	replayed.Kind = "connection.replay"
	stream <- replayed
	if event := next(); event.Kind != "connection.replay" || event.Error != "" {
		t.Fatalf("a replayed head-position frame was reported as a failure: %+v", event)
	}
	if state := client.LocalSnapshot(); len(state.Sessions) != 3 || state.Sessions[0].ID != "s0" {
		t.Fatalf("a replayed head-position frame changed the mirror: %+v", state.Sessions)
	}
}
