package remote

import (
	"sync"

	"gcode/internal/contracts"
)

// receiptBuffer is how many receipts one subscriber may fall behind before the
// hub drops its share. A receipt is not state: dropping one costs the client a
// correlation hint, which the HTTP answer and the same-id replay both still
// provide, while blocking the command plane on a stuck stream would stall every
// other device.
const receiptBuffer = 8

// receiptHub fans the command.applied frame of a submission out to the
// subscription that asked for it.
//
// Filtering rule: a subscription opened with an explicit session scope only
// receives receipts for commands of those sessions; a subscription opened
// without one ("all sessions") receives every receipt. A command that belongs to
// no session — settings.update, provider.save, storage.change and the like — is
// broadcast to every subscriber, because no subscription is a better owner of it
// than another.
//
// Trade-off: a submission is its own HTTP request and carries no link back to
// the stream that will receive the receipt, so "the subscription that asked for
// it" can only be approximated by session scope. Targeting one device would need
// a subscription identity the command plane does not have today; the receipt
// carries no state, so the wider delivery leaks nothing beyond a command id and
// the error text that the same reader could already read from the state stream.
//
// Why a hub at all: the core publishes business patches, not delivery receipts.
// The receipt is a fact about the transport (this submission arrived and either
// ran or was refused), so the adapter that accepted it is the only place that
// can state it. A subscriber that is not connected when the command runs misses
// the frame; that is the intended cost of stating it on the event stream instead
// of inventing a durable per-device inbox.
type receiptHub struct {
	mu          sync.Mutex
	next        uint64
	subscribers map[uint64]*receiptSubscriber
}

// receiptSubscriber is one open event stream. sessions is nil when the stream
// subscribed to every session.
type receiptSubscriber struct {
	sessions map[string]struct{}
	frames   chan contracts.Event
}

func newReceiptHub() *receiptHub {
	return &receiptHub{subscribers: make(map[uint64]*receiptSubscriber)}
}

// subscribe registers one stream. The returned function unregisters it and must
// run when the stream ends, or the hub keeps a channel nobody reads.
func (h *receiptHub) subscribe(sessionIDs []string) (frames <-chan contracts.Event, unsubscribe func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.next++
	subscriber := &receiptSubscriber{frames: make(chan contracts.Event, receiptBuffer)}
	if len(sessionIDs) > 0 {
		subscriber.sessions = make(map[string]struct{}, len(sessionIDs))
		for _, id := range sessionIDs {
			subscriber.sessions[id] = struct{}{}
		}
	}
	id := h.next
	h.subscribers[id] = subscriber
	return subscriber.frames, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subscribers, id)
	}
}

// publish delivers one receipt to every subscriber that accepts it. Delivery
// never blocks.
func (h *receiptHub) publish(event contracts.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, subscriber := range h.subscribers {
		if !subscriber.accepts(event) {
			continue
		}
		select {
		case subscriber.frames <- event:
		default:
			// This stream is behind; its receipt is lost, not its state.
		}
	}
}

func (s *receiptSubscriber) accepts(event contracts.Event) bool {
	if s.sessions == nil || event.SessionID == "" {
		return true
	}
	_, ok := s.sessions[event.SessionID]
	return ok
}

// publishReceipt states the result of one submission on the event stream. The
// frame carries the id, the success bit and the error text; it never carries a
// snapshot or a patch, because a receipt describes one command's outcome and no
// part of the state.
func (s Server) publishReceipt(receipts *receiptHub, commandID string, command contracts.Command, outcome idempotencyOutcome) {
	ok := outcome.ok
	receipts.publish(contracts.Event{
		SchemaVersion: contracts.SchemaVersion,
		Kind:          contracts.CommandAppliedKind,
		CommandID:     commandID,
		SessionID:     commandSessionID(command),
		OK:            &ok,
		Error:         outcome.err,
	})
}

// commandSessionID is the session a command belongs to, which decides which
// subscriptions see its receipt. Empty means the command is host-wide and every
// subscriber receives the receipt.
func commandSessionID(command contracts.Command) string {
	if command.Send != nil && command.Send.SessionID != "" {
		return command.Send.SessionID
	}
	if command.Session != nil && command.Session.ID != "" {
		return command.Session.ID
	}
	return command.SessionID
}
