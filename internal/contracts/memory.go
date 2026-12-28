package contracts

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const MaxMemoryRunes = 500

type MemorySource string

const (
	MemoryManual     MemorySource = "manual"
	MemoryUser       MemorySource = "user"
	MemoryPreference MemorySource = "preference"
	MemoryModel      MemorySource = "model"
)

// An empty ProjectID denotes a global entry. SessionID records provenance only.
type MemoryEntry struct {
	ID        string       `json:"id"`
	ProjectID string       `json:"projectId,omitempty"`
	SessionID string       `json:"sessionId,omitempty"`
	Content   string       `json:"content"`
	Source    MemorySource `json:"source"`
	CreatedAt time.Time    `json:"createdAt"`
	UpdatedAt time.Time    `json:"updatedAt"`
}

type MemoryState struct {
	Restricted  bool          `json:"restricted,omitempty"`
	Enabled     bool          `json:"enabled"`
	AutoCapture bool          `json:"autoCapture"`
	Entries     []MemoryEntry `json:"entries"`
}

func (s MemoryState) Clone() MemoryState {
	s.Entries = slices.Clone(s.Entries)
	return s
}

type EditMemoryAction string

const (
	SaveMemory          EditMemoryAction = "save"
	DeleteMemory        EditMemoryAction = "delete"
	ClearMemory         EditMemoryAction = "clear"
	ClearAllMemory      EditMemoryAction = "clear_all"
	ToggleMemory        EditMemoryAction = "toggle"
	ToggleMemoryCapture EditMemoryAction = "toggle_capture"
)

// SaveMemory with an ID edits an existing entry in place. ClearMemory affects
// exactly one scope, including when ProjectID is empty.
type EditMemory struct {
	Expected  string           `json:"expected,omitempty"`
	Action    EditMemoryAction `json:"action"`
	ID        string           `json:"id,omitempty"`
	ProjectID string           `json:"projectId,omitempty"`
	Content   string           `json:"content,omitempty"`
	Enabled   bool             `json:"enabled"`
}

// Version covers just the entries a manual edit can replace or delete.
// Entries retain their host order across desktop and mobile snapshots.
func (c EditMemory) Version(entries []MemoryEntry) string {
	if c.ID == "" && c.Action != ClearMemory && c.Action != ClearAllMemory {
		return ""
	}
	var revisions []string
	for _, entry := range entries {
		if c.Action != ClearAllMemory && entry.ProjectID != c.ProjectID || c.ID != "" && c.ID != entry.ID {
			continue
		}
		revisions = append(revisions, entry.ID+"@"+entry.UpdatedAt.Format(time.RFC3339Nano))
	}
	return strings.Join(revisions, "\n")
}

func (c EditMemory) Apply(ctx context.Context, service Mutations) error {
	return service.EditMemory(ctx, c)
}

func (c EditMemory) Clone() EditMemory { return c }

func (c EditMemory) Freeze() Operation { return c.Clone() }

func (c EditMemory) Validate() error {
	if c.ProjectID != strings.TrimSpace(c.ProjectID) || c.ID != strings.TrimSpace(c.ID) {
		return errors.New("invalid memory identifier")
	}
	switch c.Action {
	case SaveMemory:
		if strings.TrimSpace(c.Content) == "" || !utf8.ValidString(c.Content) || utf8.RuneCountInString(c.Content) > MaxMemoryRunes {
			return errors.New("memory must contain 1 to 500 characters")
		}
	case DeleteMemory:
		if c.ID == "" || c.Content != "" {
			return errors.New("memory ID is required for deletion")
		}
	case ClearMemory, ClearAllMemory, ToggleMemory, ToggleMemoryCapture:
		if c.ID != "" || c.Content != "" || (c.Action != ClearMemory && c.ProjectID != "") {
			return errors.New("unexpected memory target")
		}
	default:
		return errors.New("unknown memory action")
	}
	return nil
}
