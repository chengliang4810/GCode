package engine

import (
	"context"
	"errors"
	"testing"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func todoLists(messages []contracts.Message) []contracts.Block {
	var lists []contracts.Block
	for _, message := range messages {
		for _, block := range message.Blocks {
			if block.Kind == "todos" {
				lists = append(lists, block)
			}
		}
	}
	return lists
}

func TestTodoSnapshotProjectsOnlySuccessfulValidatedCalls(t *testing.T) {
	for _, test := range []struct {
		name, tool, status, args string
		isError, wantList        bool
	}{
		{"success", "update_plan", "completed", `{"plan":[{"step":"Verify native UI","status":"in_progress"}]}`, false, true},
		{"running", "update_plan", "running", `{"plan":[{"step":"Not committed","status":"pending"}]}`, false, false},
		{"failed", "update_plan", "failed", `{"plan":[{"step":"Rejected","status":"pending"}]}`, true, false},
		{"error result", "update_plan", "completed", `{"plan":[{"step":"Rejected","status":"pending"}]}`, true, false},
		{"invalid input", "update_plan", "completed", `{"plan":[{"step":"Invalid","status":"done"}]}`, false, false},
		{"malformed", "update_plan", "completed", `{`, false, false},
		{"unrelated", "mcp__todo__update_plan", "completed", `{"plan":[{"step":"External tool","status":"pending"}]}`, false, false},
		{"clear", "update_plan", "completed", `{"plan":[]}`, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			tool := contracts.ToolCall{ID: "call", Name: test.tool, Status: test.status, Args: test.args, IsError: test.isError}
			core := &Engine{state: contracts.Snapshot{Messages: map[string][]contracts.Message{
				"session": {{ID: "message", Role: "assistant", Blocks: []contracts.Block{{ID: "call", Kind: "tool", Tool: &tool}}}},
			}}}
			snapshot, err := core.Snapshot(context.Background(), "session")
			if err != nil {
				t.Fatal(err)
			}
			lists := todoLists(snapshot.Messages["session"])
			if (len(lists) == 1) != test.wantList {
				t.Fatalf("got %d todo lists, want list=%t", len(lists), test.wantList)
			}
			if test.wantList && test.name != "clear" {
				if lists[0].Todos[0].Text != "Verify native UI" || lists[0].Todos[0].Status != "in_progress" ||
					lists[0].ID == "" || lists[0].Todos[0].ID == "" {
					t.Fatalf("lost typed todo content or stable identity: %+v", lists[0])
				}
				lists[0].Todos[0].Text = "subscriber mutation"
				again, _ := core.Snapshot(context.Background(), "session")
				if todoLists(again.Messages["session"])[0].Todos[0].Text != "Verify native UI" {
					t.Fatal("snapshot mutation leaked into core")
				}
			}
			if len(core.state.Messages["session"][0].Blocks) != 1 {
				t.Fatal("display projection duplicated authoritative state")
			}
		})
	}
}

func TestSnapshotTodoProjectionKeepsMessagesIndependent(t *testing.T) {
	tool := &contracts.ToolCall{Name: "update_plan", Status: "completed", Args: `{"plan":[]}`}
	source := map[string][]contracts.Message{
		"text": {{ID: "a", Blocks: []contracts.Block{{Kind: "text", Text: "original"}}}},
		"todo": {{ID: "b", Blocks: []contracts.Block{{Kind: "tool", Tool: tool}}}},
	}
	core := &Engine{state: contracts.Snapshot{Messages: source}}
	snapshot := core.snapshotLocked("text", "todo")
	snapshot.Messages["text"][0].ID = "changed"
	snapshot.Messages["text"][0].Blocks[0].Text = "changed"
	snapshot.Messages["todo"][0].Blocks[0].Tool.Status = "changed"
	delete(snapshot.Messages, "text")
	if source["text"][0].ID != "a" || source["text"][0].Blocks[0].Text != "original" {
		t.Fatal("subscriber mutated the source transcript")
	}
	if len(source["todo"][0].Blocks) != 1 || tool.Status != "completed" || len(snapshot.Messages["todo"][0].Blocks) != 2 {
		t.Fatal("todo projection must only change the subscriber's copy")
	}
}

func TestTodoEventsAndResynchronizationCarryLists(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	core := &Engine{
		state: contracts.Snapshot{Messages: map[string][]contracts.Message{}},
		subs:  map[uint64]chan contracts.Event{}, done: make(chan struct{}),
	}
	events, err := core.Subscribe(ctx, "session")
	if err != nil {
		t.Fatal(err)
	}
	<-events
	var current string
	for _, event := range []agent.Event{
		{Kind: "message.start"},
		{Kind: "tool.start", Call: model.Call{ID: "one", Name: "update_plan", Arguments: `{"plan":[{"step":"First","status":"in_progress"},{"step":"Second","status":"pending"}]}`}},
		{Kind: "tool.end", Call: model.Call{ID: "one"}, Output: "success"},
		{Kind: "tool.start", Call: model.Call{ID: "two", Name: "update_plan", Arguments: `{"plan":[{"step":"First","status":"completed"},{"step":"Second","status":"completed"}]}`}},
		{Kind: "tool.end", Call: model.Call{ID: "two"}, Output: "success"},
	} {
		if err := core.applyAgentEventLocked("session", "run", &current, event, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	// Consumers see the typed checklist immediately on tool completion.
	var changed []contracts.Message
	for range 5 {
		event := <-events
		if event.Message != nil {
			changed = append(changed, *event.Message)
		}
	}
	if lists := todoLists(changed[2:3]); len(lists) != 1 || lists[0].Todos[0].Status != "in_progress" {
		t.Fatalf("first successful tool event lacks todos: %+v", lists)
	}
	assertLatest := func(messages []contracts.Message) {
		t.Helper()
		lists := todoLists(messages)
		if len(lists) != 2 || lists[1].Todos[0].Status != "completed" || lists[1].Todos[1].Status != "completed" {
			t.Fatalf("updates lost call order or completion: %+v", lists)
		}
	}
	assertLatest(changed[4:5])
	reconnected, err := core.Subscribe(ctx, "session")
	if err != nil {
		t.Fatal(err)
	}
	view := (<-reconnected).Snapshot
	assertLatest(view.Messages["session"])
	// Full state publications and slow-consumer recovery use the same view:
	// a metadata frame is either a typed delta or a whole projection, and the
	// client reaches the same checklist through contracts.ApplyPatch.
	core.publishLocked(contracts.Event{Kind: "run.finished"})
	applyTestFrame(t, view, <-events)
	assertLatest(view.Messages["session"])
	for range 300 {
		core.publishLocked(contracts.Event{Kind: "message.changed", Message: &core.state.Messages["session"][0]})
	}
	var resync *contracts.Event
	for len(events) > 0 {
		frame := <-events
		if frame.Patch != nil || frame.Snapshot != nil {
			resync = &frame
		}
	}
	if resync == nil {
		t.Fatal("slow-consumer recovery published no resynchronization frame")
	}
	applyTestFrame(t, view, *resync)
	assertLatest(view.Messages["session"])
}

// applyTestFrame applies one published frame to a client view: a whole
// projection replaces it, a typed delta rewrites the sections it names.
func applyTestFrame(t *testing.T, view *contracts.Snapshot, event contracts.Event) {
	t.Helper()
	switch {
	case event.Snapshot != nil:
		*view = *event.Snapshot
	case event.Patch != nil:
		if _, err := contracts.ApplyPatch(view, *event.Patch); err != nil && !errors.Is(err, contracts.ErrStalePatch) {
			t.Fatalf("apply %s patch: %v", event.Kind, err)
		}
	default:
		t.Fatalf("frame carries neither a patch nor a snapshot: %+v", event)
	}
}
