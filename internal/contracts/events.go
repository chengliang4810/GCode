package contracts

import "context"

// EventResumeService replays recent event metadata and text deltas before an
// authoritative snapshot. Conversation bodies are rebuilt from that snapshot.
// An expired cursor starts with a snapshot instead.
type EventResumeService interface {
	SubscribeFrom(context.Context, uint64, ...string) (<-chan Event, error)
}

// CommandAppliedKind is the delivery receipt of one submitted command. The frame
// carries CommandID, OK and (on failure) Error, and nothing else: a receipt says
// what happened to a command, never what the state is. It exists because a
// client on a retrying network cannot otherwise tell "the host never got it"
// from "the host ran it and the answer was lost" (§4.3, gate R14).
const CommandAppliedKind = "command.applied"

func (event Event) Replaces(domain PatchDomain) bool {
	if event.Update != nil {
		return event.Update.Replaces(domain)
	}
	if event.Patch != nil {
		for _, d := range event.Patch.Domains {
			if d.Domain == domain {
				return true
			}
		}
	}
	return event.Snapshot != nil
}
