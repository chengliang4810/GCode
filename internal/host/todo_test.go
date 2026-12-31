package host

import (
	"context"
	"encoding/json"
	"errors"
	sessions "gcode/internal/session"
	"gcode/internal/storage"
	"net/http"
	"sync/atomic"
	"testing"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func todoLists(messages []contracts.Message) []contracts.Block {
	var lists []contracts.Block
	for _, message := range messages {
		for _, block := range message.Blocks {
			if block.Tool.CompletedPlan() != nil {
				lists = append(lists, block)
			}
		}
	}
	return lists
}

func TestTodoRecordsOnlySuccessfulValidatedCalls(t *testing.T) {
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
			core := &Host{state: contracts.Snapshot{Messages: map[string][]contracts.Message{}}, runs: map[string]*sessions.Execution{"session": {ID: "run"}}}
			call := model.Call{ID: "call", Name: test.tool, Arguments: test.args}
			events := []agent.Event{agent.MessageStarted{}, agent.ToolStarted{Call: call}}
			if test.status != "running" {
				var err error
				if test.isError {
					err = errors.New("rejected")
				}
				events = append(events, agent.ToolEnded{Call: call, Err: err})
			}
			for _, event := range events {
				if err := core.applyAgentEvent("session", "run", event); err != nil {
					t.Fatal(err)
				}
			}
			snapshot, err := core.Snapshot(context.Background(), "session")
			if err != nil {
				t.Fatal(err)
			}
			lists := todoLists(snapshot.Messages["session"])
			if (len(lists) == 1) != test.wantList {
				t.Fatalf("got %d todo lists, want list=%t", len(lists), test.wantList)
			}
			if test.wantList && test.name != "clear" {
				if lists[0].Tool.Progress.Plan[0].Text != "Verify native UI" || lists[0].Tool.Progress.Plan[0].Status != "in_progress" ||
					lists[0].ID == "" {
					t.Fatalf("lost typed todo content or stable identity: %+v", lists[0])
				}
				lists[0].Tool.Progress.Plan[0].Text = "subscriber mutation"
				again, _ := core.Snapshot(context.Background(), "session")
				if todoLists(again.Messages["session"])[0].Tool.Progress.Plan[0].Text != "Verify native UI" {
					t.Fatal("snapshot mutation leaked into core")
				}
			}
			if len(core.state.Messages["session"][0].Blocks) != 1 {
				t.Fatal("display projection duplicated authoritative state")
			}
		})
	}
}

func TestSnapshotKeepsPlanProgressIndependent(t *testing.T) {
	tool := &contracts.ToolCall{Kind: contracts.ToolTodo, Name: "update_plan", Status: "completed", Progress: &contracts.PlanProgress{Plan: []contracts.PlanStep{{Text: "saved", Status: "pending"}}}}
	source := map[string][]contracts.Message{
		"text": {{ID: "a", Blocks: []contracts.Block{{Kind: "text", Text: "original"}}}},
		"todo": {{ID: "b", Blocks: []contracts.Block{{Kind: "tool", Tool: tool}}}},
	}
	core := &Host{state: contracts.Snapshot{Messages: source}}
	snapshot := core.snapshotLocked("text", "todo")
	snapshot.Messages["text"][0].ID = "changed"
	snapshot.Messages["text"][0].Blocks[0].Text = "changed"
	snapshot.Messages["todo"][0].Blocks[0].Tool.Status = "changed"
	snapshot.Messages["todo"][0].Blocks[0].Tool.Progress.Plan[0].Text = "changed"
	delete(snapshot.Messages, "text")
	if source["text"][0].ID != "a" || source["text"][0].Blocks[0].Text != "original" {
		t.Fatal("subscriber mutated the source transcript")
	}
	if len(source["todo"][0].Blocks) != 1 || tool.Status != "completed" || len(snapshot.Messages["todo"][0].Blocks) != 1 || tool.Progress.Plan[0].Text != "saved" {
		t.Fatal("subscriber mutated or duplicated the saved plan")
	}
}

func TestTodoEventsAndResynchronizationCarryLists(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	core := &Host{
		state:      contracts.Snapshot{Messages: map[string][]contracts.Message{}},
		background: t.Context(),
	}
	events, err := core.Subscribe(ctx, "session")
	if err != nil {
		t.Fatal(err)
	}
	<-events
	core.runs = map[string]*sessions.Execution{"session": {ID: "run"}}
	for _, event := range []agent.Event{
		agent.MessageStarted{},
		agent.ToolStarted{Call: model.Call{ID: "one", Name: "update_plan", Arguments: `{"plan":[{"step":"First","status":"in_progress"},{"step":"Second","status":"pending"}]}`}},
		agent.ToolEnded{Call: model.Call{ID: "one"}, Output: "success"},
		agent.ToolStarted{Call: model.Call{ID: "two", Name: "update_plan", Arguments: `{"plan":[{"step":"First","status":"completed"},{"step":"Second","status":"completed"}]}`}},
		agent.ToolEnded{Call: model.Call{ID: "two"}, Output: "success"},
	} {
		if err := core.applyAgentEvent("session", "run", event); err != nil {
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
	if lists := todoLists(changed[2:3]); len(lists) != 1 || lists[0].Tool.Progress.Plan[0].Status != "in_progress" {
		t.Fatalf("first successful tool event lacks todos: %+v", lists)
	}
	assertLatest := func(messages []contracts.Message) {
		t.Helper()
		lists := todoLists(messages)
		if len(lists) != 2 || lists[1].Tool.Progress.Plan[0].Status != "completed" || lists[1].Tool.Progress.Plan[1].Status != "completed" {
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
	// client reaches the same checklist through projection.FoldEvent.
	core.publishLocked(contracts.Event{Kind: "run.finished"})
	applyTestFrame(t, view, <-events)
	assertLatest(view.Messages["session"])
	for range 300 {
		core.publishLocked(contracts.Event{Kind: "message.changed", Message: &core.state.Messages["session"][0]})
	}
	var resync *contracts.Event
	for len(events) > 0 {
		frame := <-events
		if frame.Update != nil || frame.Snapshot != nil {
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
	case event.Update != nil:
		if _, err := event.Update.ApplyTo(view); err != nil {
			t.Fatalf("apply %s patch: %v", event.Kind, err)
		}
	default:
		t.Fatalf("frame carries neither a patch nor a snapshot: %+v", event)
	}
}

func TestPlanProgressRestartAndBranch(t *testing.T) {
	const prompt, answer = "Run the checks", "Working."
	call := model.Call{
		ID: "progress-call", Name: "update_plan",
		Arguments: `{"explanation":"Local check","plan":[{"step":"Build","status":"completed"},{"step":"Verify","status":"in_progress"}]}`,
	}
	var calls atomic.Int32
	first, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role, Content string
				CallID        string `json:"tool_call_id"`
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			http.Error(w, "invalid", 400)
			return
		}
		switch calls.Add(1) {
		case 1:
			goalResponse(w, model.Chat, "", &call, true)
		case 2:
			if len(body.Messages) == 0 {
				t.Error("missing progress result")
				http.Error(w, "invalid", 400)
				return
			}
			last := body.Messages[len(body.Messages)-1]
			if last.Role != "tool" || last.CallID != call.ID || last.Content != "Plan updated" {
				t.Error("second request lost the matching progress result")
			}
			goalResponse(w, model.Chat, answer, nil, true)
		default:
			http.Error(w, "unexpected call", 400)
		}
	}))
	ctx := t.Context()
	sendGoal(t, first, prompt)
	state, err := first.Snapshot(ctx)
	if err != nil || len(state.Sessions) != 1 {
		t.Fatalf("expected one parent session, got %d: %v", len(state.Sessions), err)
	}
	id := state.Sessions[0].ID
	verify := func(s contracts.Snapshot) string {
		t.Helper()
		messages := s.Messages[id]
		if len(messages) != 2 || messages[0].Role != "user" || messages[1].Role != "assistant" {
			t.Fatalf("expected a request and one aggregated reply, got %d messages", len(messages))
		}
		blocks := messages[1].Blocks
		if len(blocks) != 2 || blocks[0].Kind != "tool" || blocks[0].Tool == nil || blocks[0].Tool.ID != call.ID || blocks[0].Tool.Name != call.Name ||
			blocks[1].Kind != "text" || blocks[1].Text != answer {
			t.Fatal("expected the plan call and final answer in the same reply, in order")
		}
		key, plan := contracts.LatestProgress(messages)
		if key == "" || plan == nil || len(plan.Plan) != 2 || plan.Summary() != "1/2" || plan.Explanation != "Local check" ||
			plan.Plan[0].Text != "Build" || plan.Plan[0].Status != "completed" ||
			plan.Plan[1].Text != "Verify" || plan.Plan[1].Status != "in_progress" {
			t.Fatalf("plan on %s: %+v", key, plan)
		}
		if got := len(todoLists(messages)); got != 1 {
			t.Fatalf("received %d lists", got)
		}
		return key
	}
	key := verify(waitRunSettled(t, first, id))
	if got := calls.Load(); got != 2 {
		t.Fatalf("got %d requests, want two model rounds", got)
	}
	directory := first.storage.ConfigDirectory()
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := storage.Open(storage.Options{Directory: directory})
	if err != nil {
		t.Fatal(err)
	}
	next, err := Open(Options{Storage: data})
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if err := next.ForkSession(ctx, contracts.ForkSession{Action: contracts.ForkBranch, SessionID: id, Name: "Isolated", RequestID: "copy"}); err != nil {
		t.Fatal(err)
	}
	state, err = next.Snapshot(ctx)
	if err != nil || len(state.Sessions) != 2 || state.Sessions[0].ID == id {
		t.Fatalf("expected a separate branch after restart, got %d sessions: %v", len(state.Sessions), err)
	}
	branch := state.Sessions[0].ID
	state, err = next.Snapshot(ctx, id, branch)
	if err != nil {
		t.Fatal(err)
	}
	if verify(state) != key {
		t.Fatal("restart changed the call identity")
	}
	if _, p := contracts.LatestProgress(state.Messages[branch]); p != nil {
		t.Fatal("branch retained parent progress")
	}
	parent, child := state.Messages[id], state.Messages[branch]
	if len(child) != 2 || child[0].ID == parent[0].ID || child[1].ID == parent[1].ID ||
		len(child[1].Blocks) != 1 || child[1].Blocks[0].Kind != "text" || child[1].Blocks[0].Text != answer {
		t.Fatal("branch must keep only the request and final answer with new message IDs")
	}
	for _, sid := range []string{id, branch} {
		messages := state.Messages[sid]
		view := requireHistoryNode(t, next, sid, messages[1].ID, 2)
		if view.Nodes[0].ID != messages[0].ID || view.Nodes[0].Role != "user" || view.Nodes[0].Text != prompt ||
			view.Nodes[1].ID != messages[1].ID || view.Nodes[1].ParentID != messages[0].ID || view.Nodes[1].Role != "assistant" || view.Nodes[1].Text != answer {
			t.Fatalf("unexpected history path (branch=%t)", sid == branch)
		}
		for _, node := range view.Nodes {
			if err := next.SwitchSessionNode(ctx, sid, node.ID); err != nil {
				t.Fatalf("cannot select %q: %v", node.Text, err)
			}
			requireHistoryNode(t, next, sid, node.ID, 2)
		}
		transcript := readTestTranscript(t, next, sid)
		for name, rows := range map[string][]model.Message{"history": transcript.History, "context": transcript.Context} {
			if sid == id {
				if len(rows) != 4 || rows[1].Role != "assistant" || rows[1].ReplyID != messages[1].ID ||
					len(rows[1].Calls) != 1 || rows[1].Calls[0] != call || rows[2].Role != "tool" ||
					rows[2].CallID != call.ID || rows[2].IsError || rows[2].Text != "Plan updated" {
					t.Fatalf("parent %s lost the plan call or its result across %d records", name, len(rows))
				}
			} else if len(rows) != 2 {
				t.Fatalf("branch %s has %d records, want just the request and answer", name, len(rows))
			}
			input, final := rows[0], rows[len(rows)-1]
			if input.Role != "user" || input.SourceText != prompt || len(input.InputIDs) != 1 || input.InputIDs[0] != messages[0].ID ||
				final.Role != "assistant" || final.ReplyID != messages[1].ID || final.Text != answer || len(final.Calls) != 0 {
				t.Fatalf("%s lost the request or final reply linkage (branch=%t)", name, sid == branch)
			}
		}
	}
}
