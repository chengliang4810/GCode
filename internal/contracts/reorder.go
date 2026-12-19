package contracts

import (
	"cmp"
	"errors"
	"strings"
)

// ReorderInput moves one existing item immediately before or after another.
// Model IDs are local to ProviderID; provider and group reorders leave
// ProviderID empty. GroupID is the destination session group of a session
// reorder, empty for the ungrouped root. Project conversation moves derive
// their scope from the source session and require a target in that project.
type ReorderInput struct {
	ProviderID string `json:"providerId,omitempty"`
	GroupID    string `json:"groupId,omitempty"`
	SourceID   string `json:"sourceId"`
	TargetID   string `json:"targetId"`
	After      bool   `json:"after"`
}

type ReorderTarget uint8

const (
	ProviderOrder ReorderTarget = iota + 1
	ProviderModelOrder
	GroupOrder
	SessionOrder
	ProjectSessionOrder
	QueueOrder
)

func (r ReorderInput) Validate(target ReorderTarget) error {
	if strings.TrimSpace(r.SourceID) == "" {
		return errors.New("source ID is required for reordering")
	}
	if strings.TrimSpace(r.TargetID) == "" && target != SessionOrder {
		return errors.New("source and target IDs are required for reordering")
	}
	switch target {
	case ProjectSessionOrder:
		if r.ProviderID != "" || r.GroupID != "" {
			return errors.New("project conversation reordering does not accept provider or group scopes")
		}
	case ProviderModelOrder:
		if strings.TrimSpace(r.ProviderID) == "" {
			return errors.New("provider ID is required for model reordering")
		}
	case SessionOrder:
		if r.ProviderID != "" {
			return errors.New("session reordering does not accept a provider scope")
		}
	default:
		if r.ProviderID != "" {
			return errors.New("provider reordering does not accept a provider scope")
		}
	}
	return nil
}

// CompareProjectSessions keeps new, unpositioned conversations (order zero)
// above the saved manual list. Timestamps only break ties; activity never
// reshuffles conversations with distinct saved positions.
func CompareProjectSessions(a, b Session) int {
	if order := cmp.Compare(a.ProjectOrder, b.ProjectOrder); order != 0 {
		return order
	}
	if updated := b.UpdatedAt.Compare(a.UpdatedAt); updated != 0 {
		return updated
	}
	return cmp.Compare(a.ID, b.ID)
}
