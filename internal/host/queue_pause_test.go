package host

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestPausedQueueSurvivesReopenRetryAndFailedHandoff(t *testing.T) {
	first, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if calls.Add(1) == 1 {
			close(first)
			select {
			case <-r.Context().Done():
				return
			case <-release:
			}
			http.Error(w, "rejected input", http.StatusBadRequest)
			return
		}
		goalResponse(w, model.Chat, "Done.", nil, true)
	}))
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(core.SendMessage(ctx, contracts.SendMessage{ModelID: "goal/model", Text: "A", RequestID: "A"}))
	select {
	case <-first:
	case <-time.After(10 * time.Second):
		t.Fatal("first request did not start")
	}
	state, err := core.Snapshot(ctx)
	check(err)
	id := state.Sessions[0].ID
	send := func(text string) {
		t.Helper()
		check(core.SendMessage(ctx, contracts.SendMessage{SessionID: id, Text: text, RequestID: text}))
	}
	for _, input := range []string{"B", "D", "E"} {
		send(input)
	}
	close(release)
	state = waitIdle(t, core, id)
	pause := state.Sessions[state.SessionIndex(id)].QueuePauseID
	if pause == "" || len(state.Queue) != 3 || calls.Load() != 1 || state.Runs[0].Status != contracts.RunStatusFailed {
		t.Fatalf("pause=%q, queue=%d, calls=%d", pause, len(state.Queue), calls.Load())
	}
	b, d, e := state.Queue[0].ID, state.Queue[1].ID, state.Queue[2].ID
	resume := contracts.ResumeQueue{SessionID: id, PauseID: pause}
	assertQueue := func(want string, n int32) {
		t.Helper()
		s, err := core.Snapshot(ctx, id)
		check(err)
		if got := queueIDs(s.Queue); got != want || s.Sessions[s.SessionIndex(id)].QueuePauseID != pause || calls.Load() != n {
			t.Fatalf("queue=%q want %q, pause=%q calls=%d want %d", got, want, s.Sessions[s.SessionIndex(id)].QueuePauseID, calls.Load(), n)
		}
	}
	reopen := func() {
		t.Helper()
		dir := core.storage.ConfigDirectory()
		check(core.Close())
		store, err := storage.Open(storage.Options{Directory: dir})
		check(err)
		next, err := openTestHost(t, Options{Storage: store})
		check(err)
		core = next
		t.Cleanup(func() { _ = next.Close() })
	}
	reopen()
	assertQueue(b+","+d+","+e, 1)
	check(core.RetryMessage(ctx, contracts.RetryMessage{SessionID: id, RunID: state.Runs[0].ID, RequestID: "retry-A"}))
	waitIdle(t, core, id)
	assertQueue(b+","+d+","+e, 2)
	send("C")
	waitIdle(t, core, id)
	check(core.EditQueuedMessage(ctx, contracts.EditQueuedMessage{SessionID: id, ID: d, ExpectedText: new("D"), Text: "edited D"}))
	check(core.MoveQueuedMessage(ctx, contracts.MoveQueuedMessage{SessionID: id, Reorder: &contracts.ReorderInput{SourceID: e, TargetID: b}}))
	reopen()
	assertQueue(e+","+b+","+d, 3)
	if err := core.ResumeQueue(ctx, contracts.ResumeQueue{SessionID: id, PauseID: "older"}); !errors.Is(err, contracts.ErrQueueChanged) {
		t.Fatalf("expired resume returned %v", err)
	}
	check(core.RunQueuedMessage(ctx, contracts.RunQueuedMessage{SessionID: id, ID: b}))
	state = waitIdle(t, core, id)
	if state.Runs[len(state.Runs)-1].RequestID != "B" {
		t.Fatal("the selected row did not run")
	}
	assertQueue(e+","+d, 4)

	// Block the real index commit. The input and pause must roll back together.
	events, err := core.Subscribe(ctx, id)
	check(err)
	<-events
	index := filepath.Join(core.storage.ConfigDirectory(), "index.json")
	check(os.Rename(index, index+".held"))
	check(os.Mkdir(index, 0700))
	if err := core.EditQueuedMessage(ctx, contracts.EditQueuedMessage{SessionID: id, ID: d, ExpectedText: new("edited D"), Text: "unsaved"}); err == nil || errors.Is(err, contracts.ErrQueueChanged) {
		t.Fatalf("expected queue edit commit failure, got %v", err)
	}
	select {
	case event := <-events:
		t.Fatalf("failed edit published %s", event.Kind)
	default:
	}
	assertEdited := func() {
		t.Helper()
		s, err := core.Snapshot(ctx, id)
		check(err)
		if len(s.Queue) != 2 || s.Queue[1].ID != d || s.Queue[1].Text != "edited D" || s.Queue[1].Prompt != "edited D" {
			t.Fatalf("failed edit replaced the committed message: %+v", s.Queue)
		}
	}
	assertEdited()
	moveErr := core.MoveQueuedMessage(ctx, contracts.MoveQueuedMessage{Reorder: &contracts.ReorderInput{SourceID: d, TargetID: e}})
	assertQueue(e+","+d, 4)
	err = core.ResumeQueue(ctx, resume)
	check(os.Remove(index))
	check(os.Rename(index+".held", index))
	if moveErr == nil {
		t.Fatal("queue reordered without a durable commit")
	}
	if err == nil {
		t.Fatal("queue resumed without a durable handoff")
	}
	assertQueue(e+","+d, 4)
	reopen()
	assertQueue(e+","+d, 4)
	assertEdited()
	check(core.ResumeQueue(ctx, resume))
	state = waitQueueDone(t, core, id)
	n := len(state.Runs)
	if n != 6 || calls.Load() != 6 || state.Runs[n-2].RequestID != "E" || state.Runs[n-1].RequestID != "D" || state.Sessions[state.SessionIndex(id)].QueuePauseID != "" {
		t.Fatalf("unexpected release order or count: runs=%d, calls=%d", n, calls.Load())
	}
	if err := core.ResumeQueue(ctx, resume); !errors.Is(err, contracts.ErrQueueChanged) {
		t.Fatalf("release was reusable: %v", err)
	}
	reopen()
	pause = ""
	assertQueue("", 6)
}
