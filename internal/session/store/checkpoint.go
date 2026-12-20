package store

import (
	"maps"

	"gcode/internal/accounting"
	"gcode/internal/appusage"
	"gcode/internal/contracts"
	"gcode/internal/session"
)

type Checkpoint struct {
	attempts accounting.Attempts
	usage    appusage.Ledger
	contracts.Snapshot
	transcripts session.Transcripts
	dirty       map[string]struct{}
}

func (r *Repository) Checkpoint() Checkpoint {
	return Checkpoint{
		attempts:    maps.Clone(r.Attempts),
		usage:       maps.Clone(r.Usage),
		Snapshot:    checkpoint(*r.state),
		transcripts: r.Transcripts.Checkpoint(),
		dirty:       maps.Clone(r.Dirty),
	}
}

// Historical rows are appended or replaced. Keep their slice headers so deltas
// published while staging I/O remain visible even when that operation fails.
func checkpoint(state contracts.Snapshot) contracts.Snapshot {
	metadata := state
	metadata.Messages, metadata.Metrics = nil, nil
	metadata.Files, metadata.Commits, metadata.Changes = nil, nil, nil
	metadata = contracts.CloneSnapshot(metadata)
	metadata.Messages = maps.Clone(state.Messages)
	metadata.Files, metadata.Commits = state.Files, state.Commits
	metadata.Changes = state.Changes
	metadata.Metrics = maps.Clone(state.Metrics)
	return metadata
}

func (r *Repository) Rollback(before Checkpoint) bool {
	storageErrors := make(map[string]string)
	for _, s := range r.state.Sessions {
		if !before.transcripts.Loaded(s.ID) && r.Transcripts.Loaded(s.ID) && before.SessionIndex(s.ID) < 0 {
			r.Evict(s.ID)
			r.ReleaseEmpty(s)
		}
		if s.StorageError != "" {
			storageErrors[s.ID] = s.StorageError
		}
	}
	pending := r.Dirty
	r.Attempts = before.attempts
	r.Transcripts, r.Dirty, r.Usage = before.transcripts, before.dirty, before.usage
	if r.state.Revision != before.Revision {
		before.Revision = r.state.Revision
		for id := range pending {
			if r.Transcripts.Loaded(id) {
				r.MarkDirty(id)
			}
		}
	}
	*r.state = before.Snapshot
	for i, s := range r.state.Sessions {
		if message := storageErrors[s.ID]; message != "" {
			r.state.Sessions[i].StorageError = message
		}
	}
	return len(storageErrors) > 0
}
