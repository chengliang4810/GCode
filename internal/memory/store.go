package memory

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

var (
	errChanged   = errors.New("The memories have changed. Close this dialog and review the latest entries.")
	errDisabled  = errors.New("memory is disabled")
	errNotFound  = errors.New("memory not found in this scope")
	errDuplicate = errors.New("duplicate memory in this scope")
	errUnsafe    = errors.New("memory must be a single safe fact without credentials, tool output or embedded instructions")
)

func validateState(state contracts.MemoryState) error {
	if state.Entries == nil {
		return errors.New("missing memory entries")
	}
	ids := make(map[string]bool, len(state.Entries))
	facts := make(map[[2]string]bool, len(state.Entries))
	for _, e := range state.Entries {
		cmd := contracts.EditMemory{Action: contracts.SaveMemory, ID: e.ID, ProjectID: e.ProjectID, Content: e.Content}
		if err := cmd.Validate(); err != nil {
			return err
		}
		if e.ID == "" || ids[e.ID] || e.CreatedAt.IsZero() || e.UpdatedAt.Before(e.CreatedAt) {
			return errors.New("invalid memory identity or timestamps")
		}
		if !safeContent(e.Content) {
			return errUnsafe
		}
		key := [2]string{e.ProjectID, contentKey(e.Content)}
		if facts[key] {
			return errDuplicate
		}
		facts[key] = true
		switch e.Source {
		case contracts.MemoryModel, contracts.MemoryUser, contracts.MemoryPreference, contracts.MemoryManual:
		default:
			return errors.New("unknown memory source")
		}
		ids[e.ID] = true
	}
	return nil
}

// Published slices are immutable. Failed writes leave the previous generation intact.
func (s *Service) editLocked(cmd contracts.EditMemory, source contracts.MemorySource, sessionID string) (string, bool, error) {
	if err := cmd.Validate(); err != nil {
		return "", false, err
	}
	if !s.state.Enabled && (cmd.Action == contracts.SaveMemory || cmd.Action == contracts.ToggleMemoryCapture) {
		return "", false, errDisabled
	}
	if source == contracts.MemoryManual && cmd.Expected != cmd.Version(s.state.Entries) {
		return "", false, errChanged
	}
	next := s.state.Clone()
	switch cmd.Action {
	case contracts.ToggleMemory:
		next.Enabled = cmd.Enabled
	case contracts.ToggleMemoryCapture:
		next.AutoCapture = cmd.Enabled
	case contracts.ClearAllMemory:
		next.Entries = []contracts.MemoryEntry{}
	case contracts.ClearMemory:
		next.Entries = slices.DeleteFunc(next.Entries, func(e contracts.MemoryEntry) bool {
			return e.ProjectID == cmd.ProjectID
		})
	case contracts.DeleteMemory:
		i := entryIndex(next.Entries, cmd)
		if i < 0 {
			return "", false, errNotFound
		}
		next.Entries = slices.Delete(next.Entries, i, i+1)
	case contracts.SaveMemory:
		id, err := saveEntry(&next, cmd, source, sessionID)
		if err != nil {
			return "", false, err
		}
		cmd.ID = id
	}
	if next.Enabled == s.state.Enabled && next.AutoCapture == s.state.AutoCapture && slices.Equal(next.Entries, s.state.Entries) {
		return cmd.ID, false, nil
	}
	err := storage.WriteJSON(s.path, next)
	if err != nil {
		err = fmt.Errorf("write memory: %w", err)
		if !errors.Is(err, storage.ErrReplacementNotSynced) {
			return "", false, err
		}
	}
	s.state = next
	return cmd.ID, true, err
}

func entryIndex(entries []contracts.MemoryEntry, cmd contracts.EditMemory) int {
	return slices.IndexFunc(entries, func(e contracts.MemoryEntry) bool {
		return e.ID == cmd.ID && e.ProjectID == cmd.ProjectID
	})
}

func saveEntry(state *contracts.MemoryState, cmd contracts.EditMemory, source contracts.MemorySource, sessionID string) (string, error) {
	content := strings.TrimSpace(cmd.Content)
	if !safeContent(content) {
		return "", errUnsafe
	}
	i := entryIndex(state.Entries, cmd)
	if cmd.ID != "" && i < 0 {
		return "", errNotFound
	}
	key := contentKey(content)
	for _, e := range state.Entries {
		if e.ProjectID == cmd.ProjectID && e.ID != cmd.ID && contentKey(e.Content) == key {
			if i >= 0 {
				return "", errDuplicate
			}
			return e.ID, nil
		}
	}
	now := time.Now().UTC()
	entry := contracts.MemoryEntry{
		ProjectID: cmd.ProjectID, SessionID: sessionID, Source: source, Content: content, UpdatedAt: now,
	}
	if i < 0 {
		entry.ID = contracts.NewID("memory")
		entry.CreatedAt = now
	} else {
		current := state.Entries[i]
		if current.Content == content {
			return current.ID, nil
		}
		entry.ID, entry.CreatedAt = current.ID, current.CreatedAt
		if !entry.UpdatedAt.After(current.UpdatedAt) {
			entry.UpdatedAt = current.UpdatedAt.Add(time.Nanosecond)
		}
		state.Entries = slices.Delete(state.Entries, i, i+1)
	}
	state.Entries = slices.Insert(state.Entries, 0, entry)
	return entry.ID, nil
}
