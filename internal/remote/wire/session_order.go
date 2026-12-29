package wire

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"gcode/internal/contracts"
)

// SessionRank replaces the three order fields together. The session list itself
// stays in its original order, including pinned and archived conversations.
type SessionRank struct {
	ID           string `json:"id"`
	GroupID      string `json:"groupId,omitempty"`
	GroupOrder   int    `json:"groupOrder"`
	ProjectOrder int    `json:"projectOrder,omitempty"`
}

func sessionOrderOps(before, after []contracts.Session) ([]PatchOp, bool) {
	if len(before) != len(after) {
		return nil, false
	}
	var ranks []SessionRank
	for i := range after {
		a, b := &before[i], &after[i]
		if a.ID != b.ID {
			return nil, false
		}
		if a.GroupID != b.GroupID || a.GroupOrder != b.GroupOrder || a.ProjectOrder != b.ProjectOrder {
			ranks = append(ranks, SessionRank{ID: b.ID, GroupID: b.GroupID, GroupOrder: b.GroupOrder, ProjectOrder: b.ProjectOrder})
		}
	}
	// Reuse the reader's update and compare all fields before omitting the full rows.
	replayed, err := applySessionRanks(before, ranks)
	if err != nil || (replayed == nil) != (after == nil) {
		return nil, false
	}
	for i := range replayed {
		if reflect.DeepEqual(&replayed[i], &after[i]) {
			continue
		}
		// Loading a journal can strip the monotonic clock from an otherwise
		// identical timestamp. Check the actual wire value of that row.
		left, leftErr := json.Marshal(&replayed[i])
		right, rightErr := json.Marshal(&after[i])
		if leftErr != nil || rightErr != nil || !bytes.Equal(left, right) {
			return nil, false
		}
	}
	if len(ranks) == 0 {
		return nil, true
	}
	return []PatchOp{{Domain: contracts.DomainSessions, Op: PatchOpSessionOrder, Ranks: ranks}}, true
}

func applySessionRanks(sessions []contracts.Session, ranks []SessionRank) ([]contracts.Session, error) {
	index := make(map[string]int, len(sessions))
	for i := range sessions {
		id := sessions[i].ID
		if _, exists := index[id]; exists || id == "" {
			return nil, fmt.Errorf("%w: invalid session id %q", ErrSessionOrder, id)
		}
		index[id] = i
	}
	next := slices.Clone(sessions)
	for _, rank := range ranks {
		i, ok := index[rank.ID]
		if !ok || rank.GroupOrder < 0 || rank.ProjectOrder < 0 {
			return nil, fmt.Errorf("%w: invalid rank for %q", ErrSessionOrder, rank.ID)
		}
		delete(index, rank.ID)
		next[i].GroupID = rank.GroupID
		next[i].GroupOrder = rank.GroupOrder
		next[i].ProjectOrder = rank.ProjectOrder
	}
	return next, nil
}
