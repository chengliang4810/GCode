package contracts

import (
	"errors"
	"testing"
)

func TestSendMessageDeliveryRequiresActiveTarget(t *testing.T) {
	state := Snapshot{Runs: []Run{{ID: "run", SessionID: "chat", Status: RunStatusRunning}}}
	for _, delivery := range []string{DeliveryFollowUp, DeliverySteer} {
		send := SendMessage{SessionID: "chat", Text: "detail"}
		send.SetActiveDelivery(state, delivery)
		if err := send.Validate(); err != nil || send.RunID != "run" || send.Delivery != delivery {
			t.Fatalf("delivery %s: run=%q err=%v", delivery, send.RunID, err)
		}
		withoutSession := send.Clone()
		withoutSession.SessionID = ""
		if err := withoutSession.Validate(); !errors.Is(err, ErrRunChanged) {
			t.Fatalf("%s without session: %v", delivery, err)
		}
		send.SetActiveDelivery(Snapshot{}, delivery)
		if err := send.Validate(); !errors.Is(err, ErrRunChanged) || send.RunID != "" {
			t.Fatalf("%s after stop: run=%q err=%v", delivery, send.RunID, err)
		}
	}
	for _, send := range []SendMessage{{SessionID: "chat", RunID: "run"}, {SessionID: "chat", Delivery: "later"}} {
		if send.Validate() == nil {
			t.Fatalf("accepted invalid delivery %q, run=%q", send.Delivery, send.RunID)
		}
	}
}
