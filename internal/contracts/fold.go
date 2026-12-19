package contracts

import (
	"errors"
	"maps"
)

var ErrConflictingEventShapes = errors.New("event carries both snapshot and update")

func FoldEvent(held Snapshot, event Event) (Snapshot, bool, error) {
	if event.Snapshot != nil && event.Update != nil {
		return held, false, ErrConflictingEventShapes
	}
	if event.Snapshot != nil {
		next := *event.Snapshot
		if event.FilesUnchanged {
			next.Files = held.Files
		}
		if event.AutomationRunsUnchanged {
			next.AutomationRuns = held.AutomationRuns
		}
		if event.MessagesUnchanged {
			next.Messages = PruneMessages(held.Messages, held.Sessions, next.Sessions)
		}
		return next, true, nil
	}
	if event.Update != nil {
		next := held
		applied, err := event.Update.ApplyTo(&next)
		if err != nil {
			return held, false, err
		}
		return next, applied, nil
	}
	return held, false, nil
}

func PruneMessages(messages map[string][]Message, before, after []Session) map[string][]Message {
	if len(messages) == 0 || len(before) == 0 {
		return messages
	}
	afterIDs := make(map[string]struct{}, len(after))
	for _, session := range after {
		afterIDs[session.ID] = struct{}{}
	}
	pruned := false
	for _, session := range before {
		if _, kept := afterIDs[session.ID]; kept {
			continue
		}
		if _, cached := messages[session.ID]; !cached {
			continue
		}
		if !pruned {
			messages = maps.Clone(messages)
			pruned = true
		}
		delete(messages, session.ID)
	}
	return messages
}
