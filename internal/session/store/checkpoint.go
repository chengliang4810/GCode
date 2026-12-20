package store

import (
	"maps"

	"gcode/internal/contracts"
	"gcode/internal/session"
)

type Checkpoint struct {
	contracts.Snapshot
	transcripts session.Transcripts
	dirty       map[string]struct{}
}

func (r *Repository) Checkpoint() Checkpoint {
	return Checkpoint{Snapshot: checkpoint(*r.state), transcripts: r.Transcripts.Checkpoint(), dirty: maps.Clone(r.Dirty)}
}

// Historical rows are appended or replaced. Keep their slice headers so deltas
// published while staging I/O remain visible even when that operation fails.
func checkpoint(state contracts.Snapshot) contracts.Snapshot {
	metadata := state
	metadata.Messages, metadata.Metrics, metadata.ApplicationUsage = nil, nil, nil
	metadata.Files, metadata.Commits, metadata.Changes, metadata.ModelRequests = nil, nil, nil, nil
	metadata = contracts.CloneSnapshot(metadata)
	metadata.Messages = maps.Clone(state.Messages)
	metadata.Files, metadata.Commits = state.Files, state.Commits
	metadata.Changes, metadata.ModelRequests = state.Changes, state.ModelRequests
	metadata.Metrics = maps.Clone(state.Metrics)
	if state.ApplicationUsage != nil {
		usage := *state.ApplicationUsage
		usage.Records = maps.Clone(usage.Records)
		metadata.ApplicationUsage = &usage
	}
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
	r.Transcripts, r.Dirty = before.transcripts, before.dirty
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
