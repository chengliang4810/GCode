package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/remote"
)

func TestNewConversationSelectionCancelsPendingSubscription(t *testing.T) {
	started := make(chan struct{})
	stopped := make(chan struct{})
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(stopped)
	}))
	defer host.Close()
	client, err := remote.NewClient(host.URL, strings.Repeat("x", 24))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	l := &link{client: client, conn: ctx}
	watch := l.prepareWatch("first", 0)
	done := make(chan error, 1)
	go func() { done <- watch() }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("subscription did not start")
	}
	_ = l.prepareWatch("second", 0)
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("superseded subscription kept its connection")
	}
	<-done
	if l.history.watchFailed {
		t.Fatal("superseded subscription marked the new selection as failed")
	}
}

// messagesDomain encodes one patch's message section exactly as the host does:
// the section value, not a per-entry delta.
func messagesDomain(t *testing.T, bodies map[string][]contracts.Message) contracts.DomainPatch {
	t.Helper()
	value, err := json.Marshal(bodies)
	if err != nil {
		t.Fatalf("encode the message section: %v", err)
	}
	return contracts.DomainPatch{Domain: contracts.DomainMessages, Value: value}
}

// openConversation is the state a phone holds after opening a conversation: the
// scoped subscription's own snapshot, carrying that conversation's bodies.
func openConversation(t *testing.T, id string) *mirror {
	t.Helper()
	m := newMirror()
	snapshot := contracts.Snapshot{
		Sessions: []contracts.Session{{ID: id, Title: "A conversation"}},
		Messages: map[string][]contracts.Message{id: {reply("m1", id, "the history the person is reading")}},
		Revision: 10,
	}
	if _, err := m.apply(contracts.Event{Kind: "snapshot", Revision: 10, Snapshot: &snapshot}); err != nil {
		t.Fatalf("open the conversation: %v", err)
	}
	if len(m.state.Messages[id]) != 1 {
		t.Fatalf("the conversation's history was not adopted: %+v", m.state.Messages)
	}
	return m
}

// 回归：连接被重建后（中继或宿主重启，手机自动重连、界面没有任何提示），在
// 对话页发送一条消息，2 秒内整页变成「这个对话还没有消息。」，历史全部看不见
// （docs/investigations/relay-only-2026-12-01/polish.md §2.2）。
//
// 这里的帧序列就是真机上发生的那几条：
//
//  1. 会话页的 scope 订阅先给一份带正文的快照；
//  2. 连接被重建：流结束与自动重连只发两个 connection.* 帧，它们不改变投影，
//     也不重新进入会话；
//  3. 发送后宿主最先发的 queue.changed / run.started 带 messages 域，而该域是
//     「按订阅 scope 过滤后的投影」。这条会话的正文此刻不在宿主的内存投影里
//     （引用归零被卸载，internal/engine/session_views.go 的 evictSessionLocked），
//     于是域里**没有**这条会话——不是「空」，是「没带」。
//
// 客户端把「没带」读成「没有」，整段替换把已持历史盖掉。修复的判据就是这一条：
// 一个没点名该会话的 messages 域，不得清空客户端已持的正文。
func TestSendAfterTheConnectionWasRebuiltKeepsTheTranscript(t *testing.T) {
	m := openConversation(t, "s1")

	// 连接被重建：流断开，随后自动重连。两条帧都不带状态。
	for _, kind := range []string{"connection.disconnected", "connection.connected"} {
		if changed, err := m.apply(contracts.Event{Kind: kind}); err != nil || changed {
			t.Fatalf("%s: changed=%v err=%v, want a frame that changes nothing", kind, changed, err)
		}
	}

	// 重建后宿主的第一帧：发送把这条会话排进队列，messages 域随帧发出，但
	// 投影里没有这条会话的正文。
	queue := contracts.PatchSet{
		Revision: 11,
		Sequence: 1,
		Base:     10,
		Domains:  []contracts.DomainPatch{messagesDomain(t, map[string][]contracts.Message{})},
	}
	if _, err := m.apply(contracts.Event{Kind: "queue.changed", Patch: &queue, Revision: 11}); err != nil {
		t.Fatalf("fold the queue frame: %v", err)
	}
	if got := m.state.Messages["s1"]; len(got) != 1 {
		t.Fatalf("a messages section that names no conversation cleared %q: %+v", "s1", got)
	}

	// 运行开始：同一形状的第二帧。
	running := contracts.PatchSet{
		Revision: 12,
		Sequence: 2,
		Base:     11,
		Domains:  []contracts.DomainPatch{messagesDomain(t, map[string][]contracts.Message{})},
	}
	if _, err := m.apply(contracts.Event{Kind: "run.started", Patch: &running, Revision: 12}); err != nil {
		t.Fatalf("fold the run frame: %v", err)
	}

	rows := transcriptRows(m.state.Messages["s1"], false)
	if len(rows) != 1 {
		t.Fatalf("the conversation page has %d rows after sending, want the history it was showing", len(rows))
	}
	if rows[0].Text != "the history the person is reading" {
		t.Fatalf("the row reads %q", rows[0].Text)
	}

	bodies := append([]contracts.Message{}, m.state.Messages["s1"]...)
	bodies = append(bodies, reply("m2", "s1", "reply after reconnect"))
	finished := contracts.PatchSet{
		Revision: 13,
		Sequence: 3,
		Base:     12,
		Domains:  []contracts.DomainPatch{messagesDomain(t, map[string][]contracts.Message{"s1": bodies})},
	}
	event := contracts.Event{Kind: "run.finished", Patch: &finished, Revision: 13}
	if changed, err := m.apply(event); err != nil || !changed {
		t.Fatalf("apply new reply: changed=%v err=%v", changed, err)
	}
	if changed, err := m.apply(event); err != nil || changed {
		t.Fatalf("replay of new reply: changed=%v err=%v", changed, err)
	}
	rows = transcriptRows(m.state.Messages["s1"], false)
	if len(rows) != 2 || rows[0].Text != "the history the person is reading" || rows[1].Text != "reply after reconnect" {
		t.Fatalf("want original history followed by one new reply, got %+v", rows)
	}
}

// 修复不能把「明确说清空」也一起饶过：一条点名了该会话、值为空列表的 messages
// 域就是宿主在说这条会话现在没有正文（压缩回滚、会话被清空），客户端必须照做。
func TestMessagesSectionThatNamesAConversationStillClearsIt(t *testing.T) {
	m := openConversation(t, "s1")

	cleared := contracts.PatchSet{
		Revision: 11,
		Sequence: 1,
		Base:     10,
		Domains:  []contracts.DomainPatch{messagesDomain(t, map[string][]contracts.Message{"s1": {}})},
	}
	if _, err := m.apply(contracts.Event{Kind: "run.finished", Patch: &cleared, Revision: 11}); err != nil {
		t.Fatalf("fold the clearing frame: %v", err)
	}
	if got := m.state.Messages["s1"]; len(got) != 0 {
		t.Fatalf("a named conversation was not cleared: %+v", got)
	}
}

// 一条会话被明确删除时，正文也要跟着走：删除帧的 messages 域同样点名了它
// （session.deleted 的域集合含 messages），所以上面的规则不留下无主的正文。
func TestDeletingAConversationDropsItsBodies(t *testing.T) {
	m := openConversation(t, "s1")

	deleted := contracts.PatchSet{
		Revision: 11,
		Sequence: 1,
		Base:     10,
		Domains: []contracts.DomainPatch{
			messagesDomain(t, map[string][]contracts.Message{}),
		},
		Ops: []contracts.PatchOp{{Op: contracts.PatchOpRemove, Domain: contracts.DomainSessions, ID: "s1"}},
	}
	if _, err := m.apply(contracts.Event{Kind: "session.deleted", Patch: &deleted, Revision: 11}); err != nil {
		t.Fatalf("fold the delete frame: %v", err)
	}
	// The session row is gone, so the transcript is unreachable from the list and
	// its rows no longer render; the person sees the conversation list without it.
	if len(sessionRows(m.state)) != 0 {
		t.Fatalf("the deleted conversation is still listed: %+v", sessionRows(m.state))
	}
}
