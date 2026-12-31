package host

import (
	"context"
	"encoding/json"
	sessions "gcode/internal/session"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/projection"
)

func queueCore(t *testing.T) (*Host, string) {
	t.Helper()
	core, _ := resourceCore(t)
	ctx := context.Background()
	if err := core.CreateSession(ctx, contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return core, state.Sessions[0].ID
}

func queuedRow(sessionID, id, text string, at time.Time) contracts.QueuedMessage {
	return contracts.QueuedMessage{ID: id, SessionID: sessionID, Text: text, Prompt: text, CreatedAt: at}
}

func TestIdleDrainHandsOverOneQueuedMessage(t *testing.T) {
	core, sessionID := queueCore(t)
	base := time.Now()
	core.mu.Lock()
	defer core.mu.Unlock()
	core.state.Queue = []contracts.QueuedMessage{
		queuedRow(sessionID, "one", "ONE", base),
		queuedRow(sessionID, "two", "TWO", base.Add(time.Second)),
		queuedRow(sessionID, "three", "THREE", base.Add(2*time.Second)),
	}
	if messages, err := core.pendingInputsLocked(sessionID); err != nil || len(messages) != 0 {
		t.Fatal("follow-up entered the active turn")
	}
	core.state.Queue[2].Delivery = "steer"
	pending, err := core.pendingInputsLocked(sessionID)
	if err != nil || len(pending) != 1 || pending[0].Text != "THREE" || !pending[0].UserInput || len(core.state.Queue) != 3 {
		t.Fatalf("steering pending=%+v err=%v", pending, err)
	}
}

func TestQueueMoveReordersWithinTheSession(t *testing.T) {
	core, sessionID := queueCore(t)
	ctx := t.Context()
	base := time.Now()
	core.mu.Lock()
	core.state.Queue = []contracts.QueuedMessage{
		queuedRow(sessionID, "a", "A", base),
		queuedRow(sessionID, "b", "B", base.Add(time.Second)),
		queuedRow(sessionID, "c", "C", base.Add(2*time.Second)),
	}
	core.mu.Unlock()
	events, err := core.Subscribe(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	<-events
	check := func(err error, want string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		select {
		case event := <-events:
			if event.Kind != contracts.EventQueueChanged || event.SessionID != sessionID {
				t.Fatalf("unexpected event %s for session %q", event.Kind, event.SessionID)
			}
		default:
			t.Fatal("missing queue change")
		}
		state, err := core.Snapshot(ctx, sessionID)
		if err != nil {
			t.Fatal(err)
		}
		if got := queueIDs(state.Queue); got != want {
			t.Fatalf("queue = %s, want %s", got, want)
		}
	}
	check(core.MoveQueuedMessage(ctx, contracts.MoveQueuedMessage{SessionID: sessionID, Reorder: &contracts.ReorderInput{SourceID: "c", TargetID: "a"}}), "c,a,b")
	check(core.MoveQueuedMessage(ctx, contracts.MoveQueuedMessage{Reorder: &contracts.ReorderInput{SourceID: "c", TargetID: "b", After: true}}), "a,b,c")
	check(core.EditQueuedMessage(ctx, contracts.EditQueuedMessage{ID: "a", ExpectedText: new("A"), Text: "updated"}), "a,b,c")
	check(core.RemoveQueuedMessage(ctx, contracts.RemoveQueuedMessage{ID: "a"}), "b,c")

	core.mu.Lock()
	core.state.Queue = append(core.state.Queue, queuedRow("other", "x", "X", base))
	core.mu.Unlock()
	if err := core.MoveQueuedMessage(ctx, contracts.MoveQueuedMessage{Reorder: &contracts.ReorderInput{SourceID: "x", TargetID: "b"}}); err == nil {
		t.Fatal("a cross-session move was accepted")
	}
	core.mu.Lock()
	defer core.mu.Unlock()
	if got := queueIDs(core.state.Queue); got != "b,c,x" {
		t.Fatalf("refused move changed the order: %s", got)
	}
}

func queueIDs(queue []contracts.QueuedMessage) string {
	ids := make([]string, len(queue))
	for i, queued := range queue {
		ids[i] = queued.ID
	}
	return strings.Join(ids, ",")
}

func TestQueueActionsRespectExplicitSession(t *testing.T) {
	core, owner := queueCore(t)
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	other := core.state.Sessions[0].ID
	now := time.Now()
	core.state.Queue = []contracts.QueuedMessage{queuedRow(owner, "a", "A", now), queuedRow(owner, "b", "B", now)}
	var runtime sessions.Runtime
	stopping, execution, err := runtime.Begin(t.Context())
	if err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	defer execution.Finish(nil)
	core.runs[owner] = execution
	core.mu.Unlock()
	for _, command := range []contracts.Operation{
		contracts.RemoveQueuedMessage{ID: "a", SessionID: other},
		contracts.SteerQueuedMessage{ID: "a", SessionID: other, RunID: "other-run"},
		contracts.MoveQueuedMessage{Reorder: &contracts.ReorderInput{SourceID: "b", TargetID: "a"}, SessionID: other},
		contracts.EditQueuedMessage{ID: "a", SessionID: other, ExpectedText: new("A"), Text: "changed"},
	} {
		if err := command.Apply(t.Context(), core); err == nil {
			t.Errorf("%T accepted a queue row from another conversation", command)
		}
	}
	if stopping.Err() != nil {
		t.Error("the other conversation interrupted the owner")
	}
	core.mu.Lock()
	defer core.mu.Unlock()
	if queueIDs(core.state.Queue) != "a,b" || core.state.Queue[0].Delivery == "steer" {
		t.Fatalf("another conversation changed the owner's queue: %+v", core.state.Queue)
	}
}

func TestQueueHandoffFailurePreservesOrder(t *testing.T) {
	core, sessionID := queueCore(t)
	core.mu.Lock()
	defer core.mu.Unlock()
	now := time.Now()
	core.state.Queue = []contracts.QueuedMessage{queuedRow(sessionID, "first", "First", now), queuedRow(sessionID, "second", "Second", now)}
	core.state.Queue[0].ModelID = "missing/model"
	if _, err := core.handoffNextQueuedLocked(sessionID); err == nil {
		t.Fatal("started a turn with a missing model")
	}
	if got := queueIDs(core.state.Queue); got != "first,second" {
		t.Fatalf("failed handoff reordered the queue: %s", got)
	}
}

func TestQueueSteeringJoinsTurnAndFollowUpsRunSeparately(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	var mu sync.Mutex
	var asked []string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		last := ""
		if messages, ok := body["messages"].([]any); ok {
			for _, raw := range messages {
				message, _ := raw.(map[string]any)
				if text, ok := message["content"].(string); ok && message["role"] == "user" {
					last = text
				}
			}
		}
		mu.Lock()
		asked = append(asked, last)
		first := len(asked) == 1
		mu.Unlock()
		if first {
			once.Do(func() { close(started) })
			select {
			case <-r.Context().Done():
				return
			case <-release:
			}
		}
		goalResponse(w, model.Chat, "Reply.", nil, true)
	})
	core, _ := goalTestCore(t, model.Chat, handler)
	ctx := context.Background()
	if err := core.SendMessage(ctx, contracts.SendMessage{Text: "first", ModelID: "goal/model"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the first request did not start")
	}
	state, _ := core.Snapshot(ctx)
	sessionID := state.Sessions[0].ID
	events, err := core.Subscribe(t.Context(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"queued one", "queued two"} {
		if err := core.SendMessage(ctx, contracts.SendMessage{Text: text, SessionID: sessionID}); err != nil {
			t.Fatal(err)
		}
	}
	state, _ = core.Snapshot(ctx, sessionID)
	if len(state.Queue) != 2 || state.Queue[0].Text != "queued one" || state.Queue[1].Text != "queued two" {
		t.Fatalf("queue = %+v", state.Queue)
	}
	if err := core.EditQueuedMessage(ctx, contracts.EditQueuedMessage{ID: state.Queue[0].ID, SessionID: sessionID, ExpectedText: &state.Queue[0].Text, Text: "edited one"}); err != nil {
		t.Fatal(err)
	}
	if err := core.SteerQueuedMessage(ctx, contracts.SteerQueuedMessage{ID: state.Queue[1].ID, SessionID: sessionID, RunID: contracts.ActiveRunID(state, sessionID)}); err != nil {
		t.Fatal(err)
	}
	state, _ = core.Snapshot(ctx, sessionID)
	if len(state.Queue) != 2 || state.Queue[0].Text != "edited one" || !state.Queue[1].Steering() {
		t.Fatalf("pending rows: %+v", state.Queue)
	}
	close(release)
	state = waitQueueDone(t, core, sessionID)
	if len(asked) != 3 {
		t.Fatalf("model requests = %q, want three requests", asked)
	}
	for i, want := range []string{"first", "queued two", "edited one"} {
		if !strings.Contains(asked[i], want) {
			t.Fatalf("request %d = %q, want %q", i+1, asked[i], want)
		}
	}
	if len(state.Queue) != 0 {
		t.Fatalf("queue did not drain: %+v", state.Queue)
	}
	var subscribed contracts.Snapshot
	queueEvents := 0
	for len(events) > 0 {
		event := <-events
		if event.Kind == contracts.EventQueueChanged {
			queueEvents++
			if event.SessionID != sessionID {
				t.Errorf("queue event %d missing the owning session", queueEvents)
			}
		}
		subscribed, _, err = projection.FoldEvent(subscribed, event)
		if err != nil {
			t.Fatalf("fold %s: %v", event.Kind, err)
		}
	}
	if queueEvents < 4 {
		t.Fatalf("got %d queue events, expected both sends, edit and steering", queueEvents)
	}
	if len(subscribed.Queue) != 0 || len(subscribed.Runs) != len(state.Runs) {
		t.Fatalf("subscriber ended with queue %s and %d runs", queueIDs(subscribed.Queue), len(subscribed.Runs))
	}
	var texts []string
	for _, message := range state.Messages[sessionID] {
		if message.Role == "user" {
			for _, block := range message.Blocks {
				texts = append(texts, block.Text)
			}
		}
	}
	if strings.Join(texts, "|") != "first|queued two|edited one" {
		t.Fatalf("transcript order = %v", texts)
	}
	if len(state.Runs) != 2 || state.Runs[0].Status != contracts.RunStatusCompleted || state.Runs[1].Status != contracts.RunStatusCompleted {
		t.Fatal(state.Runs)
	}
	for _, row := range state.Messages[sessionID] {
		if row.Role == "user" && row.Blocks[0].Text == "queued two" && row.TurnID != state.Runs[0].ID {
			t.Fatalf("steering started another turn: %+v", row)
		}
	}
}

func waitQueueDone(t *testing.T, core *Host, sessionID string) contracts.Snapshot {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		state, err := core.Snapshot(context.Background(), sessionID)
		if err != nil {
			t.Fatal(err)
		}
		if len(state.Queue) == 0 && len(state.Sessions) > 0 && state.Sessions[0].Status == contracts.Idle &&
			len(state.Runs) > 0 && state.Runs[len(state.Runs)-1].Status != "running" {
			return state
		}
		if time.Now().After(deadline) {
			t.Fatalf("queue did not settle: %+v", state)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStopRestoresSteeringAsEditableFollowUps(t *testing.T) {
	core, sid := startBlockingShell(t)
	ctx := t.Context()
	state, _ := core.Snapshot(ctx, sid)
	for _, delivery := range []string{"follow-up", "steer"} {
		cmd := contracts.SendMessage{Text: delivery, SessionID: sid}
		cmd.SetActiveDelivery(state, delivery)
		if err := core.SendMessage(ctx, cmd); err != nil {
			t.Fatal(err)
		}
	}
	if err := core.StopMessage(ctx, contracts.StopMessage{SessionID: sid, RunID: contracts.ActiveRunID(state, sid)}); err != nil {
		t.Fatal(err)
	}
	state = waitRunSettled(t, core, sid)
	if state.Sessions[state.SessionIndex(sid)].QueuePauseID == "" || len(state.Queue) != 2 || state.Queue[0].Text != "follow-up" || state.Queue[1].Text != "steer" || state.Queue[1].Steering() {
		t.Fatalf("undelivered messages: %+v", state.Queue)
	}
	row := state.Queue[1]
	if err := core.EditQueuedMessage(ctx, contracts.EditQueuedMessage{ID: row.ID, SessionID: sid, ExpectedText: &row.Text, Text: "edited"}); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	disk, err := core.journal.Read(state.Sessions[0], core.journal.Records[sid])
	core.mu.Unlock()
	if err != nil || len(disk.Queue) != 2 || disk.Queue[1].Text != "edited" || disk.Queue[1].Steering() {
		t.Fatalf("saved queue: %+v, %v", disk.Queue, err)
	}
}

func TestDeniedTurnPreservesCompaction(t *testing.T) {
	core, sid := queueCore(t)
	defer pinSessionView(t, core, sid)()
	core.mu.Lock()
	defer core.mu.Unlock()
	before := model.Message{Role: "assistant", Text: "long transcript"}
	compact := model.Message{Role: "user", Text: "summary"}
	denied := model.Message{Role: "user", Text: "denied input", InputIDs: []string{"denied"}, UserInput: true}
	core.journal.Transcripts[sid].History = []model.Message{before, denied}
	core.journal.Transcripts[sid].Context = []model.Message{compact, denied}
	run := &sessions.Execution{SideChat: core.journal.Transcripts[sid].SideChatBoundary()}
	core.rejectHookInputLocked(sid, "denied", run)
	if len(core.journal.Transcripts[sid].History) != 1 || core.journal.Transcripts[sid].History[0].Text != before.Text || len(core.journal.Transcripts[sid].Context) != 1 || core.journal.Transcripts[sid].Context[0].Text != compact.Text || len(run.SideChat.History) != 1 || len(run.SideChat.Context) != 1 {
		t.Fatal("rejection replaced a compacted context or kept the blocked input")
	}
}

func TestQueueValidatesAttachmentsBeforeAcceptance(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var ready sync.Once
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ready.Do(func() { close(started) })
		select {
		case <-r.Context().Done():
			return
		case <-release:
			goalResponse(w, model.Chat, "Accepted.", nil, true)
		}
	}))
	var done sync.Once
	finish := func() { done.Do(func() { close(release) }) }
	defer finish()
	ctx := t.Context()
	uploaded, err := core.ImportAttachments(ctx, contracts.AttachmentImportRequest{Clipboard: &contracts.ClipboardAttachment{Name: "original.txt", Data: []byte("real content")}})
	if err != nil {
		t.Fatal(err)
	}
	actual := uploaded[0]
	forged := contracts.Attachment{ID: actual.ID, Name: "forged", AssetRef: "file:///forged", LocalPath: "forged", StorageRootID: "unknown"}
	first := contracts.SendMessage{RequestID: "first", ModelID: "goal/model", Text: "Inspect", Attachments: []contracts.Attachment{forged}}
	if err = core.SendMessage(ctx, first); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first input not processed")
	}
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := state.Sessions[0].ID
	removed, err := core.ImportAttachments(ctx, contracts.AttachmentImportRequest{SessionID: id, Clipboard: &contracts.ClipboardAttachment{Name: "removed.txt", Data: []byte("gone")}})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(core.storage.Directory(), "uploads", removed[0].ID)); err != nil {
		t.Fatal(err)
	}
	if err = core.SendMessage(ctx, contracts.SendMessage{SessionID: id, Text: "unavailable", Attachments: removed}); err == nil {
		t.Fatal("unreadable upload accepted")
	}

	for _, delivery := range []string{contracts.DeliverySteer, contracts.DeliveryFollowUp} {
		send := contracts.SendMessage{SessionID: id, Text: "queued " + delivery, RequestID: delivery, Attachments: []contracts.Attachment{{ID: "missing"}}}
		send.SetActiveDelivery(state, delivery)
		if err = core.SendMessage(ctx, send); err == nil || !strings.Contains(err.Error(), "attachment not found") {
			t.Errorf("unknown attachment accepted for %s: %v", delivery, err)
		}
		send.Attachments[0] = forged
		if err = core.SendMessage(ctx, send); err != nil {
			t.Fatal(err)
		}
	}
	state, err = core.Snapshot(ctx, id)
	if err != nil || len(state.Queue) != 2 {
		t.Fatalf("queue size = %d, err %v", len(state.Queue), err)
	}
	for _, row := range state.Queue {
		if len(row.Attachments) != 1 || row.Attachments[0] != actual {
			t.Errorf("queued %s: %+v", row.Delivery, row.Attachments)
		}
	}
	finish()
	state = waitQueueDone(t, core, id)
	var got []string
	for _, msg := range state.Messages[id] {
		if msg.Role != "user" {
			continue
		}
		got = append(got, msg.RequestID)
		if len(msg.Blocks) != 2 || msg.Blocks[1].Attachment == nil || *msg.Blocks[1].Attachment != actual {
			t.Errorf("message %s: %+v", msg.RequestID, msg.Blocks)
		}
	}
	if strings.Join(got, ",") != "first,steer,follow-up" {
		t.Fatalf("accepted inputs = %q", got)
	}
}
