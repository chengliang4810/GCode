package contracts

import "errors"

// FoldEvent answers the one question every client asks of a subscription frame:
// given the state I already hold, what state does this frame leave me with?
//
// The answer lives here once because both clients that speak the protocol need
// it: the desktop shell (same process as the core) and the remote client that a
// mobile or another host uses. If they folded snapshots differently, a partial
// snapshot would clear one client's collections and keep another's, and the two
// clients would disagree about state the host never changed.
//
// A frame is authoritative in exactly one of two shapes:
//
//   - a snapshot replaces the held state, except for the collections the host
//     marked unchanged for this subscriber: those keep the held value instead of
//     being read as "now empty";
//   - a patch merges the typed delta into a copy and reports whether it changed
//     anything. A patch the client already applied is a normal replay after a
//     reconnect, not an error.
//
// A snapshot's Messages section is the exception that needs a flag instead of a
// value: SessionProjection only fills in the conversations the subscription is
// scoped to, so a subscriber with no scope receives no bodies at all. An empty
// map therefore cannot be read as "every conversation is now empty" — the host
// says which one it means with messagesUnchanged, and the client keeps the
// bodies it already holds when that flag is set.
//
// A frame with neither shape has no whole-state meaning (a streaming delta, a
// command receipt, a notification) and leaves the state untouched.
//
// The returned state shares its unchanged slices and maps with held on purpose:
// frames are decoded once and never reused, so copying whole sections here would
// reintroduce the per-frame clone this protocol exists to remove. Callers own the
// value they pass in; FoldEvent never mutates it in place.
func FoldEvent(held Snapshot, event Event) (Snapshot, bool, error) {
	if event.Snapshot != nil {
		next := *event.Snapshot
		if event.FilesUnchanged {
			next.Files = held.Files
		}
		if event.WorkflowRunsUnchanged {
			next.WorkflowRuns = held.WorkflowRuns
		}
		if event.AutomationRunsUnchanged {
			next.AutomationRuns = held.AutomationRuns
		}
		if event.MessagesUnchanged {
			next.Messages = held.Messages
		}
		return next, true, nil
	}
	if event.Patch == nil {
		return held, false, nil
	}
	next := held
	applied, err := ApplyPatch(&next, *event.Patch)
	switch {
	case errors.Is(err, ErrStalePatch):
		return held, false, nil
	case err != nil:
		return held, false, err
	default:
		return next, applied, nil
	}
}
