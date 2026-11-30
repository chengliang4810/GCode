package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
)

// The mirror is the phone's whole business surface, so its tests are the ones
// that stand in for the app: they fold the same frames the host sends.

func textBlock(id, text string) contracts.Block {
	return contracts.Block{ID: id, Kind: "text", Text: text}
}

func reply(id, session, text string) contracts.Message {
	return contracts.Message{
		ID:        id,
		SessionID: session,
		Role:      "assistant",
		CreatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		Blocks:    []contracts.Block{textBlock(id+"-text", text)},
	}
}

func TestMirrorSnapshotReplacesState(t *testing.T) {
	m := newMirror()
	m.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "old"}}}
	snapshot := contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "new", Title: "New"}},
		Messages: map[string][]contracts.Message{"new": {reply("m1", "new", "hello")}},
		Revision: 7,
	}
	changed, err := m.apply(contracts.Event{Kind: "snapshot", Revision: 7, Snapshot: &snapshot})
	if err != nil || !changed {
		t.Fatalf("snapshot frame: changed=%v err=%v", changed, err)
	}
	if len(m.state.Sessions) != 1 || m.state.Sessions[0].ID != "new" {
		t.Fatalf("sessions were not replaced: %+v", m.state.Sessions)
	}
	if got := m.state.Messages["new"][0].Blocks[0].Text; got != "hello" {
		t.Fatalf("messages were not adopted: %q", got)
	}
}

func TestMirrorPartialSnapshotKeepsDeclaredUnchangedCollections(t *testing.T) {
	m := newMirror()
	m.state = contracts.Snapshot{
		Files:        []contracts.File{{Path: "kept.go"}},
		WorkflowRuns: []contracts.WorkflowRun{{ID: "run-kept"}},
	}
	partial := contracts.Snapshot{Sessions: []contracts.Session{{ID: "s1"}}}
	_, err := m.apply(contracts.Event{
		Kind:                    "snapshot",
		Snapshot:                &partial,
		FilesUnchanged:          true,
		WorkflowRunsUnchanged:   true,
		AutomationRunsUnchanged: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// The host said these did not change. Folding must keep them, not clear them.
	if len(m.state.Files) != 1 || m.state.Files[0].Path != "kept.go" {
		t.Fatalf("files were cleared by a partial snapshot: %+v", m.state.Files)
	}
	if len(m.state.WorkflowRuns) != 1 || m.state.WorkflowRuns[0].ID != "run-kept" {
		t.Fatalf("workflow runs were cleared by a partial snapshot: %+v", m.state.WorkflowRuns)
	}
}

func TestMirrorAppliesSessionPatch(t *testing.T) {
	m := newMirror()
	m.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "s1", Title: "Before"}}, Revision: 3}
	value, err := json.Marshal([]contracts.Session{{ID: "s1", Title: "After"}})
	if err != nil {
		t.Fatal(err)
	}
	patch := contracts.PatchSet{
		Revision: 4,
		Base:     3,
		Domains:  []contracts.DomainPatch{{Domain: contracts.DomainSessions, Value: value}},
	}
	changed, err := m.apply(contracts.Event{Kind: "session.updated", Revision: 4, Patch: &patch})
	if err != nil || !changed {
		t.Fatalf("patch frame: changed=%v err=%v", changed, err)
	}
	if m.state.Sessions[0].Title != "After" {
		t.Fatalf("patch was not applied: %+v", m.state.Sessions)
	}
}

func TestMirrorUnknownDomainRejectsTheWholeFrame(t *testing.T) {
	m := newMirror()
	m.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "s1", Title: "Before"}}, Revision: 3}
	patch := contracts.PatchSet{
		Revision: 4,
		Base:     3,
		Domains:  []contracts.DomainPatch{{Domain: contracts.PatchDomain("invented"), Value: json.RawMessage(`[]`)}},
	}
	_, err := m.apply(contracts.Event{Kind: "session.updated", Revision: 4, Patch: &patch})
	if err == nil {
		t.Fatal("an unknown domain must be reported, not skipped")
	}
	if m.state.Revision != 3 || m.state.Sessions[0].Title != "Before" {
		t.Fatalf("a rejected frame changed the projection: %+v", m.state)
	}
}

func TestMirrorUpsertsWholeMessage(t *testing.T) {
	m := newMirror()
	m.state = contracts.Snapshot{Messages: map[string][]contracts.Message{"s1": {reply("m1", "s1", "first")}}}
	edited := reply("m1", "s1", "edited")
	if changed, _ := m.apply(contracts.Event{Kind: "message.changed", SessionID: "s1", Message: &edited}); !changed {
		t.Fatal("a whole-message frame must change the projection")
	}
	if got := m.state.Messages["s1"][0].Blocks[0].Text; got != "edited" {
		t.Fatalf("message was not replaced: %q", got)
	}
	added := reply("m2", "s1", "second")
	if changed, _ := m.apply(contracts.Event{Kind: "message.changed", SessionID: "s1", Message: &added}); !changed {
		t.Fatal("a new message must change the projection")
	}
	if len(m.state.Messages["s1"]) != 2 {
		t.Fatalf("a new message was not appended: %+v", m.state.Messages["s1"])
	}
}

func TestMirrorAppendsDeltaOntoTheBody(t *testing.T) {
	m := newMirror()
	m.state = contracts.Snapshot{Messages: map[string][]contracts.Message{"s1": {reply("m1", "s1", "Hello")}}}
	if changed, _ := m.apply(contracts.Event{Kind: "message.delta", SessionID: "s1", MessageID: "m1", BlockKind: "text", Text: " world"}); !changed {
		t.Fatal("a delta must change the projection")
	}
	if got := m.state.Messages["s1"][0].Blocks[0].Text; got != "Hello world" {
		t.Fatalf("delta was not appended: %q", got)
	}
	// The buffer follows the body it last produced: after an authoritative
	// replacement (the next test) it starts again from the new value instead of
	// appending onto stale text.
	if changed, _ := m.apply(contracts.Event{Kind: "message.delta", SessionID: "s1", MessageID: "m1", BlockKind: "text", Text: "!"}); !changed {
		t.Fatal("a second delta must change the projection")
	}
	if got := m.state.Messages["s1"][0].Blocks[0].Text; got != "Hello world!" {
		t.Fatalf("second delta = %q", got)
	}
	// A delta for a conversation the projection never loaded is not a change: it
	// belongs to a screen this phone is not showing.
	if changed, _ := m.apply(contracts.Event{Kind: "message.delta", SessionID: "other", MessageID: "m9", BlockKind: "text", Text: "x"}); changed {
		t.Fatal("a delta for an unknown conversation must be ignored")
	}
}

func TestMirrorIgnoresFramesThatDescribeNoState(t *testing.T) {
	m := newMirror()
	m.state = contracts.Snapshot{Revision: 5}
	for _, kind := range []string{"command.applied", "notification", "error", "connection.open"} {
		changed, err := m.apply(contracts.Event{Kind: kind, Text: "x"})
		if err != nil || changed {
			t.Fatalf("%s: changed=%v err=%v", kind, changed, err)
		}
	}
	if m.state.Revision != 5 {
		t.Fatalf("a stateless frame moved the revision: %d", m.state.Revision)
	}
}

func TestSessionRowsOrderAndFilter(t *testing.T) {
	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	state := contracts.Snapshot{
		Sessions: []contracts.Session{
			{ID: "old", Title: "Old", UpdatedAt: base},
			{ID: "new", Title: "New", UpdatedAt: base.Add(time.Hour)},
			{ID: "pinned", Title: "Pinned", Pinned: true, PinOrder: 0, UpdatedAt: base.Add(-time.Hour)},
			{ID: "archived", Title: "Archived", Archived: true, UpdatedAt: base.Add(2 * time.Hour)},
			{ID: "side", Title: "Side", SideChat: true, UpdatedAt: base.Add(2 * time.Hour)},
			{ID: "sub", Title: "Subagent", ParentSessionID: "new", UpdatedAt: base.Add(2 * time.Hour)},
			{ID: "untitled", UpdatedAt: base},
		},
		Messages: map[string][]contracts.Message{"new": {reply("m1", "new", "a"), reply("m2", "new", "b")}},
	}
	rows := sessionRows(state)
	var ids []string
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	want := []string{"pinned", "new", "old", "untitled"}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("rows = %v, want %v", ids, want)
	}
	if rows[1].Subtitle != "2 messages" {
		t.Fatalf("subtitle = %q", rows[1].Subtitle)
	}
	if rows[3].Title != "untitled" {
		t.Fatalf("an untitled session must fall back to its id: %q", rows[3].Title)
	}
}

func TestTranscriptRowsCapAndSummarizeBlocks(t *testing.T) {
	messages := make([]contracts.Message, 0, transcriptLimit+20)
	for i := 0; i < transcriptLimit+20; i++ {
		messages = append(messages, contracts.Message{
			ID:        "m" + string(rune('a'+i%26)) + strings.Repeat("x", i%3),
			SessionID: "s1",
			Role:      "assistant",
			Blocks:    []contracts.Block{textBlock("b", "text")},
		})
	}
	rows := transcriptRows(messages)
	if len(rows) != transcriptLimit {
		t.Fatalf("rows = %d, want the newest %d", len(rows), transcriptLimit)
	}

	tooled := []contracts.Message{{
		ID:     "m1",
		Role:   "assistant",
		Blocks: []contracts.Block{textBlock("t", "done"), {ID: "c", Kind: "tool", Tool: &contracts.ToolCall{}}, {ID: "q", Kind: "question"}},
	}}
	rows = transcriptRows(tooled)
	if len(rows) != 1 || rows[0].Text != "done" {
		t.Fatalf("text block was not kept: %+v", rows)
	}
	if rows[0].Tool != "Tool call, Question" {
		t.Fatalf("tool summary = %q", rows[0].Tool)
	}
	if rows[0].Author != "GCode" {
		t.Fatalf("author = %q", rows[0].Author)
	}
}

func TestMirrorDropsPendingDeltaAfterAuthoritativeBody(t *testing.T) {
	m := newMirror()
	m.state = contracts.Snapshot{Messages: map[string][]contracts.Message{"s1": {reply("m1", "s1", "Hi")}}}
	if _, err := m.apply(contracts.Event{Kind: "message.delta", SessionID: "s1", MessageID: "m1", BlockKind: "text", Text: " there"}); err != nil {
		t.Fatal(err)
	}
	// The host then sends the whole body, which supersedes what was streamed.
	whole := reply("m1", "s1", "Hi there, final")
	if _, err := m.apply(contracts.Event{Kind: "message.changed", SessionID: "s1", Message: &whole}); err != nil {
		t.Fatal(err)
	}
	// A delta that arrives after the replacement is appended once, from the body.
	if _, err := m.apply(contracts.Event{Kind: "message.delta", SessionID: "s1", MessageID: "m1", BlockKind: "text", Text: "!"}); err != nil {
		t.Fatal(err)
	}
	if got := m.state.Messages["s1"][0].Blocks[0].Text; got != "Hi there, final!" {
		t.Fatalf("text = %q", got)
	}
}

// 发送之后宿主会发整份快照（命令派发尾部的 catch-all 帧）。没有会话 scope 的
// 订阅者在这类帧里拿不到正文，所以帧声明 messagesUnchanged：折叠必须保留手机
// 手里的历史，否则对话页会在发送那一刻变成“这个对话还没有消息”
// （docs/investigations/relay-only-2026-12-01/device.md §6.1）。
func TestMirrorKeepsTranscriptWhenTheFrameCarriesNoBodies(t *testing.T) {
	m := newMirror()
	m.adoptShell(contracts.ShellSnapshot{
		Revision: 4,
		Sessions: []contracts.Session{{ID: "s1", Title: "Books", ModelID: "gpt"}},
		Messages: map[string][]contracts.Message{"s1": {reply("m1", "s1", "the library has three books")}},
	})
	// 一次发送走完命令尾部：宿主发布 state.changed，客户端收到整份快照。
	frame := contracts.Snapshot{
		Revision: 5,
		Sessions: []contracts.Session{{ID: "s1", Title: "Books", ModelID: "gpt"}},
	}
	if _, err := m.apply(contracts.Event{Kind: "state.changed", Revision: 5, Snapshot: &frame, MessagesUnchanged: true}); err != nil {
		t.Fatal(err)
	}
	rows := transcriptRows(m.state.Messages["s1"])
	if len(rows) != 1 || rows[0].Text != "the library has three books" {
		t.Fatalf("a frame that carried no bodies cleared the transcript: %+v", rows)
	}
	// 新回复仍然照常落地：正文的权威来源是 message.changed 帧与分页读取。
	next := reply("m2", "s1", "added Neuromancer")
	if _, err := m.apply(contracts.Event{Kind: "message.changed", SessionID: "s1", Revision: 6, Message: &next}); err != nil {
		t.Fatal(err)
	}
	if rows := transcriptRows(m.state.Messages["s1"]); len(rows) != 2 || rows[1].Text != "added Neuromancer" {
		t.Fatalf("the reply after the frame was lost: %+v", rows)
	}
}
