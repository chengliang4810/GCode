package queue

import (
	"errors"
	"testing"

	"gcode/internal/contracts"
)

func TestQueuePauseOnlyGatesUserFollowUpsInItsSession(t *testing.T) {
	state := contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "a"}, {ID: "b"}},
		Queue: []contracts.QueuedMessage{
			{ID: "a1", SessionID: "a", Delivery: contracts.DeliverySteer},
			{ID: "b1", SessionID: "b", Delivery: contracts.DeliveryFollowUp},
			{ID: "job", SessionID: "a", Source: "background", Delivery: contracts.DeliverySteer},
		},
	}
	if !Settle(&state, "a", true) || state.Queue[0].Steering() || !state.Queue[2].Steering() {
		t.Fatal("interruption did not preserve the sources")
	}
	pause := state.Sessions[0].QueuePauseID
	if pause == "" || Next(&state, "a") != 2 || Next(&state, "b") != 1 {
		t.Fatal("pause blocked an internal result or another session")
	}
	Remove(&state, 2)
	if Settle(&state, "a", false) || Next(&state, "a") != -1 {
		t.Fatal("successful background work released the queue")
	}
	restore := Remove(&state, 0)
	if state.Sessions[0].QueuePauseID != "" {
		t.Fatal("pause outlived the last user input")
	}
	restore()
	if state.Sessions[0].QueuePauseID != pause || Next(&state, "a") != -1 {
		t.Fatal("rollback lost the pause")
	}
	Remove(&state, 0)
	var err error
	state.Queue, err = Append(state.Queue, state.Sessions[0], contracts.SendMessage{Text: "fresh"}, "fresh")
	if err != nil || Next(&state, "a") != 1 {
		t.Fatalf("a new queue inherited the old pause: %v", err)
	}
	Settle(&state, "a", true)
	if _, err = Resume(&state, contracts.ResumeQueue{SessionID: "a", PauseID: pause}); !errors.Is(err, contracts.ErrQueueChanged) || Next(&state, "a") != -1 {
		t.Fatal("an old release opened the new queue")
	}
}
