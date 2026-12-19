package store

import (
	"gcode/internal/attachmentio"
	"gcode/internal/contracts"
	"slices"
)

func (e *Repository) StageDeletion(deleted map[string]string) []string {
	if e.PendingCleanup == nil {
		e.PendingCleanup = make(map[string]Cleanup)
	}
	ids := make([]string, 0, len(deleted))
	for _, session := range e.state.Sessions {
		if deleted[session.ID] == "" {
			continue
		}
		job := e.deletedAssets(session)
		ids = append(ids, session.ID)
		e.PendingCleanup[session.ID] = job
		if session.ManagedExecution() && deleted[session.ParentSessionID] == "" {
			e.MarkDirty(session.ParentSessionID)
		}
		delete(e.state.Messages, session.ID)
		delete(e.state.ContextUsage, session.ID)
	}
	e.state.Sessions = slices.DeleteFunc(e.state.Sessions, func(s contracts.Session) bool { return deleted[s.ID] != "" })
	e.state.ModelRequests = slices.DeleteFunc(slices.Clone(e.state.ModelRequests), func(r contracts.ModelRequest) bool { return deleted[r.SessionID] != "" })
	e.state.Runs = slices.DeleteFunc(e.state.Runs, func(r contracts.Run) bool { return deleted[r.SessionID] != "" })
	e.state.Changes = slices.DeleteFunc(slices.Clone(e.state.Changes), func(c contracts.Change) bool { return deleted[c.SessionID] != "" })
	e.state.Queue = slices.DeleteFunc(e.state.Queue, func(q contracts.QueuedMessage) bool { return deleted[q.SessionID] != "" })
	for i, job := range e.state.Automations {
		if deleted[job.LastSessionID] != "" {
			e.state.Automations[i].LastSessionID = ""
		}
	}
	e.state.Terminals = slices.DeleteFunc(e.state.Terminals, func(t contracts.Terminal) bool { return deleted[t.SessionID] != "" })
	return ids
}

func (e *Repository) deletedAssets(session contracts.Session) Cleanup {
	refs := e.Images[session.ID]
	candidates := slices.Concat(refs.Attachments, refs.Queued)
	job := Cleanup{
		RootID: session.StorageRootID, Workspace: session.CWD, Record: e.Records[session.ID],
		Images:      refs.Hashes,
		Outputs:     slices.Clone(e.OutputRefs[session.ID]),
		Attachments: make(map[string]string),
	}
	if _, dirty := e.Dirty[session.ID]; dirty && e.Transcripts.Loaded(session.ID) {
		live := e.liveRecord(session.ID)
		job.Outputs = append(job.Outputs, toolOutputFiles(live)...)
		candidates = append(candidates, attachmentIDsInRecord(live, attachmentIDs(e.state.Attachments))...)
	}
	// Forks may refer to an upload on a different root long after its catalog row is released.
	for _, item := range e.state.Attachments {
		if slices.Contains(candidates, item.ID) && item.AssetRef == attachmentio.ManagedRef(item.StorageRootID, item.ID) {
			job.Attachments[item.ID] = item.StorageRootID
		}
	}
	return job
}
