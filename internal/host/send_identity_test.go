package host

import (
	"net/http"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestSendRequestIdentitySurvivesQueueHandoff(t *testing.T) {
	release := make(chan struct{})
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
			goalResponse(w, model.Chat, "Done.", nil, true)
		case <-r.Context().Done():
		}
	}))
	ctx := t.Context()
	first := contracts.SendMessage{
		RequestID: "first-request", Text: "Identical text", ModelID: "goal/model",
	}
	if err := first.Apply(ctx, core); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sessionID := state.Sessions[0].ID
	state, err = core.Snapshot(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if state.Messages[sessionID][0].RequestID != first.RequestID {
		t.Fatal("accepted user message lost its request identity")
	}
	queued := first.Clone()
	queued.SessionID, queued.RequestID = sessionID, "queued-request"
	for range 2 {
		if err := queued.Apply(ctx, core); err != nil {
			t.Fatal(err)
		}
	}
	state, _ = core.Snapshot(ctx, sessionID)
	if len(state.Queue) != 1 || state.Queue[0].RequestID != queued.RequestID {
		t.Fatalf("queue lost request identity or duplicated a retry: %+v", state.Queue)
	}
	close(release)
	state = waitQueueDone(t, core, sessionID)
	requestIDs := []string{}
	for _, message := range state.Messages[sessionID] {
		if message.Role == "user" {
			requestIDs = append(requestIDs, message.RequestID)
		}
	}
	if len(requestIDs) != 2 || requestIDs[0] != first.RequestID || requestIDs[1] != queued.RequestID {
		t.Fatalf("handoff lost the submitted request identities: %v", requestIDs)
	}
	// Once the queued run has ended, its original request must still be
	// recognized through the persisted user message rather than sent again.
	if err := queued.Apply(ctx, core); err != nil {
		t.Fatal(err)
	}
	after, _ := core.Snapshot(ctx, sessionID)
	if len(after.Messages[sessionID]) != len(state.Messages[sessionID]) || len(after.Queue) != 0 {
		t.Fatal("retry after handoff duplicated an accepted input")
	}
}

func TestAcceptedSteeringReplayKeepsItsRun(t *testing.T) {
	release := make(chan struct{})
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
			goalResponse(w, model.Chat, "Done.", nil, true)
		case <-r.Context().Done():
		}
	}))
	ctx := t.Context()
	sendGoal(t, core, "First")
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := state.Sessions[0].ID
	runID := contracts.ActiveRunID(state, id)
	steer := contracts.SendMessage{SessionID: id, RunID: runID, RequestID: "steer", Delivery: contracts.DeliverySteer, Text: "Correction"}
	if err := core.SendMessage(ctx, steer); err != nil {
		t.Fatal(err)
	}
	close(release)
	state = waitIdle(t, core, id)
	if len(state.Runs) != 1 || len(state.Queue) != 0 || state.Runs[0].Status != contracts.RunStatusCompleted {
		t.Fatalf("unexpected runs: %+v", state.Runs)
	}
	if err := core.SendMessage(ctx, steer); err != nil {
		t.Fatal(err)
	}
	state, err = core.Snapshot(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, m := range state.Messages[id] {
		if m.RequestID == steer.RequestID && m.Role == "user" {
			count++
			if m.TurnID != runID {
				t.Fatal("steering was attached to a different run")
			}
		}
	}
	if count != 1 || len(state.Runs) != 1 || len(state.Queue) != 0 {
		t.Fatal("an accepted steering request was delivered more than once")
	}
}
