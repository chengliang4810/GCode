package desktop

import (
	"reflect"
	"testing"

	"gcode/internal/contracts"
)

func TestTranscriptStreamTracksTodoAcrossTailAndHistoryChanges(t *testing.T) {
	a := testApp(t)
	id := a.state.Sessions[0].ID
	makePlan := func(text string) contracts.Block {
		return contracts.Block{ID: "plan", Kind: "tool", Tool: &contracts.ToolCall{
			Kind: contracts.ToolTodo, Status: "completed",
			Progress: &contracts.PlanProgress{Plan: []contracts.PlanStep{{Text: text, Status: "in_progress"}}},
		}}
	}
	first := contracts.Message{ID: "first", SessionID: id, Role: "assistant", Blocks: []contracts.Block{makePlan("earlier")}}
	tail := contracts.Message{ID: "last", SessionID: id, Role: "assistant", Streaming: true}
	a.state.Messages[id] = []contracts.Message{first, tail}
	update := func(message contracts.Message) {
		t.Helper()
		a.applyTranscriptMessage(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: id, Message: &message})
		got, want := a.sessionTodo(id), latestTodoWrite(a.state.Messages[id])
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("streaming plan = %+v, full history = %+v", got, want)
		}
	}
	update(tail)
	tail.Blocks = []contracts.Block{makePlan("live")}
	update(tail)
	tail.Blocks = nil
	update(tail)
	first.Blocks = []contracts.Block{makePlan("edited")}
	update(first)
	update(tail)
	first.Blocks = nil
	update(first)
	update(tail)
	tail.Streaming = false
	update(tail)
}

func TestTranscriptStreamOwnsOnlyPrivateHistory(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	id := a.sessionID
	host := contracts.CloneSnapshot(a.Snapshot())
	host.Revision++
	host.Messages[id] = []contracts.Message{{
		ID: "tail", SessionID: id, Role: "assistant", Streaming: true,
		Blocks: []contracts.Block{{ID: "reply", Kind: "text", Text: "start"}},
	}}
	a.apply(host)
	delta := func(text string) {
		a.applyEvent(contracts.Event{Kind: contracts.EventMessageDelta, Revision: a.state.Revision + 1,
			SessionID: id, MessageID: "tail", BlockKind: "text", Text: text})
	}
	delta(" one")
	private := a.state.Messages[id]
	blocks := private[0].Blocks
	delta(" two")
	if !sameTranscriptSource(private, a.state.Messages[id]) || private[0].Blocks[0].Text != "start one two" {
		t.Fatal("consecutive updates did not reuse private history")
	}
	if host.Messages[id][0].Blocks[0].Text != "start" || blocks[0].Text != "start one" {
		t.Fatal("changed the host snapshot or previously displayed blocks")
	}
	published := a.Snapshot()
	delta(" three")
	if sameTranscriptSource(published.Messages[id], a.state.Messages[id]) ||
		published.Messages[id][0].Blocks[0].Text != "start one two" || a.state.Messages[id][0].Blocks[0].Text != "start one two three" {
		t.Fatal("updated a published slice or lost the stream prefix")
	}
	private = a.state.Messages[id]
	message := private[0].Clone()
	message.Blocks[0].Text = "replacement"
	a.applyEvent(contracts.Event{Kind: contracts.EventMessageChanged, Revision: a.state.Revision + 1,
		SessionID: id, Message: &message})
	delta(" four")
	if !sameTranscriptSource(private, a.state.Messages[id]) || private[0].Blocks[0].Text != "replacement four" ||
		message.Blocks[0].Text != "replacement" || published.Messages[id][0].Blocks[0].Text != "start one two" {
		t.Fatal("message replacement retained old text or shared mutable input")
	}
	host.Revision = a.state.Revision + 1
	a.applyEvent(contracts.Event{Kind: contracts.EventSnapshot, Revision: host.Revision, Snapshot: &host})
	delta(" reconnected")
	if host.Messages[id][0].Blocks[0].Text != "start" || a.state.Messages[id][0].Blocks[0].Text != "start reconnected" {
		t.Fatal("reconnect reused an obsolete stream or modified the replacement snapshot")
	}
	a.releaseUnrequestedSessionProjections(nil)
	if a.transcriptStreams[id] != nil {
		t.Fatal("unsubscribed stream retained its history")
	}
}

func TestTranscriptStreamInvalidatesPendingProjection(t *testing.T) {
	a := steeringApp(t)
	id := a.sessionID
	message := contracts.Message{ID: "tail", SessionID: id, Role: "assistant", Streaming: true,
		Blocks: []contracts.Block{{ID: "reply", Kind: "text", Text: "first"}}}
	a.state.Messages[id] = nil
	a.applyEvent(contracts.Event{Kind: contracts.EventMessageChanged, Revision: a.state.Revision + 1,
		SessionID: id, Message: &message})
	before := a.projectedMessages(id)
	if len(before) != 2 || before[1].ID != steeringMessageID("queue-steer") {
		t.Fatal("missing steering row")
	}
	a.applyEvent(contracts.Event{Kind: contracts.EventMessageDelta, Revision: a.state.Revision + 1,
		SessionID: id, MessageID: "tail", BlockKind: "text", Text: " update"})
	after := a.projectedMessages(id)
	if len(after) != 2 || after[1].ID != before[1].ID || after[0].Blocks[0].Text != "first update" ||
		before[0].Blocks[0].Text != "first" {
		t.Fatal("pending projection hid the stream or changed an earlier view")
	}
}

func TestTranscriptStreamInvalidatesUnrenderedTail(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	id := a.sessionID
	a.state.Messages[id] = nil
	message := contracts.Message{ID: "tail", SessionID: id, Role: "assistant", Streaming: true,
		Blocks: []contracts.Block{{ID: "reply", Kind: "text", Text: "first"}}}
	replace := func() {
		a.applyEvent(contracts.Event{Kind: contracts.EventMessageChanged, Revision: a.state.Revision + 1,
			SessionID: id, Message: &message})
	}
	replace()
	cache := a.activePaneTranscript()
	entries := cache.entriesFor(a.state.Revision, id, a.state.Messages[id], false)
	cache.conversationFor(entries, false)
	message.Blocks = append(message.Blocks, contracts.Block{ID: "extra", Kind: "text", Text: "added"})
	replace()
	message.Blocks[1].Text = "latest"
	replace()
	entries = cache.entriesFor(a.state.Revision, id, a.state.Messages[id], false)
	rows := cache.conversationFor(entries, false)
	if len(rows) != 2 || rows[1].Key != "tail:extra" || cache.tail.rows[1].Block.Text != "latest" {
		t.Fatal("reused a stale projection after changing the row structure twice before a frame")
	}
}
