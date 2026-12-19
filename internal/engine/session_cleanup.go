package engine

import (
	"errors"
	"gcode/internal/applog"
	"gcode/internal/attachmentio"
	sessionstore "gcode/internal/session/store"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

type sessionCleanup struct {
	id string
	sessionstore.Cleanup
	owner *sessionToolSet
}

func (e *Engine) newSessionCleanupLocked(session contracts.Session) sessionCleanup {
	refs := e.journal.Images[session.ID]
	candidates := slices.Concat(refs.Attachments, refs.Queued)
	job := sessionCleanup{id: session.ID, Cleanup: sessionstore.Cleanup{
		RootID: session.StorageRootID, Workspace: session.CWD, Record: e.journal.Records[session.ID],
		Images:      refs.Hashes,
		Outputs:     slices.Clone(e.journal.OutputRefs[session.ID]),
		Attachments: make(map[string]string),
	}}
	if _, dirty := e.journal.Dirty[session.ID]; dirty && e.journal.Transcripts.Loaded(session.ID) {
		live := e.liveCleanupRecordLocked(session.ID)
		job.Outputs = append(job.Outputs, sessionstore.ToolOutputFiles(live)...)
		candidates = append(candidates, sessionstore.AttachmentIDsInRecord(live, sessionstore.AttachmentIDs(e.state.Attachments))...)
	}
	// Forks may refer to an upload on a different root long after its catalog row is released.
	for _, item := range e.state.Attachments {
		if slices.Contains(candidates, item.ID) && item.AssetRef == attachmentio.ManagedRef(item.StorageRootID, item.ID) {
			job.Attachments[item.ID] = item.StorageRootID
		}
	}
	return job
}

func (e *Engine) enqueueSessionCleanupLocked(job sessionCleanup) {
	e.sessionCleanup = append(e.sessionCleanup, job)
	if e.cleanupDone != nil {
		return
	}
	done := make(chan struct{})
	e.cleanupDone = done
	// Queue installation and Close share the transaction gate. The storage lock
	// stays open until the worker drains every accepted job.
	e.wg.Go(func() { e.drainSessionCleanup(done) })
}

// retryPendingSessionCleanupLocked schedules durable cleanup records after a
// storage/root availability event. The active worker remains the single owner
// of the in-memory queue, so a retry never duplicates an accepted deletion.
func (e *Engine) retryPendingSessionCleanupLocked() {
	if e.closed || e.cleanupDone != nil {
		return
	}
	for id, job := range e.journal.PendingCleanup {
		e.enqueueSessionCleanupLocked(sessionCleanup{id: id, Cleanup: job})
	}
}

func (e *Engine) drainSessionCleanup(done chan struct{}) {
	for {
		e.mu.Lock()
		if len(e.sessionCleanup) == 0 {
			e.sessionCleanup = nil
			e.cleanupDone = nil
			close(done)
			e.mu.Unlock()
			return
		}
		job := e.sessionCleanup[0]
		e.sessionCleanup[0] = sessionCleanup{}
		e.sessionCleanup = e.sessionCleanup[1:]
		e.mu.Unlock()
		if e.cleanDeletedSession(job) {
			e.mu.Lock()
			delete(e.journal.PendingCleanup, job.id)
			e.mu.Unlock()
		}
	}
}

func (e *Engine) cleanDeletedSession(job sessionCleanup) bool {
	if job.owner != nil {
		job.owner.tasks.Close()
	}
	logErr := storage.RemoveSessionLogs(e.storage, job.id)
	if logErr != nil {
		applog.Printf(applog.Storage, "", "remove session log %q: %v", job.id, logErr)
	}
	if job.Record == "" {
		return logErr == nil
	}
	if _, err := e.storage.Resolve(job.RootID); err != nil {
		return false
	}
	session := contracts.Session{ID: job.id, StorageRootID: job.RootID, CWD: job.Workspace}
	owned, err := e.journal.OwnedOutputs(session)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false
	}
	outputs := append(slices.Clone(job.Outputs), owned...)
	folder, err := e.journal.OpenDirectory(session.StorageRootID, session.ID)
	if err == nil {
		_, err = storage.ReadSessionJournal(folder, job.Record, io.Discard)
		_ = folder.Close()
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false
	}
	outputs = slices.Compact(slices.Sorted(slices.Values(outputs)))
	if (len(outputs) != 0 || len(job.Attachments) != 0) && !e.cleanUnreferencedSessionAssets(outputs, job.Attachments) {
		return false
	}
	if !e.journal.CleanImages(&e.mu, job.RootID, job.Images) {
		return false
	}
	if err := e.removeHookTranscript(session); err != nil && !errors.Is(err, os.ErrNotExist) {
		applog.Printf(applog.Storage, "", "remove hook transcript %q: %v", job.id, err)
		return false
	}
	if err := e.removeSessionPlans(session); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err := e.journal.Remove(job.RootID, job.id, job.Record); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false
	}
	e.journal.ReleaseEmpty(session)
	return logErr == nil
}

func (e *Engine) cleanUnreferencedSessionAssets(outputs []string, attachments map[string]string) bool {
	ids := slices.Collect(maps.Keys(attachments))
	e.mu.Lock()
	records := maps.Clone(e.journal.Records)
	keepOutputs, keepAttachments := make(map[string]bool), make(map[string]bool)
	keep := func(paths, uploads []string) {
		for _, path := range paths {
			keepOutputs[filepath.Clean(path)] = true
		}
		for _, id := range uploads {
			keepAttachments[id] = true
		}
	}
	for _, session := range e.state.Sessions {
		id := session.ID
		refs := e.journal.Images[id]
		keep(e.journal.OutputRefs[id], refs.Attachments)
		for _, id := range refs.Queued {
			keepAttachments[id] = true
		}
		if _, dirty := e.journal.Dirty[id]; dirty && e.journal.Transcripts.Loaded(id) {
			live := e.liveCleanupRecordLocked(id)
			keep(sessionstore.ToolOutputFiles(live), sessionstore.AttachmentIDsInRecord(live, ids))
		}
	}
	ok := e.collectDeletedAttachmentsLocked(attachments, keepAttachments)
	e.mu.Unlock()
	if !ok {
		return false
	}
	for id, root := range attachments {
		if keepAttachments[id] {
			continue
		}
		if err := e.removeAttachmentFile(root, id); err != nil {
			return false
		}
	}
	for _, path := range outputs {
		if !keepOutputs[path] {
			if err := e.journal.RemoveOutput(path, records); err != nil && !errors.Is(err, os.ErrNotExist) {
				return false
			}
		}
	}
	return true
}

func (e *Engine) collectDeletedAttachmentsLocked(candidates map[string]string, keep map[string]bool) bool {
	if len(candidates) == 0 {
		return true
	}
	before := e.state.Attachments
	var unused []contracts.Attachment
	after := slices.DeleteFunc(slices.Clone(before), func(item contracts.Attachment) bool {
		if root, found := candidates[item.ID]; found && !keep[item.ID] && root == item.StorageRootID {
			unused = append(unused, item)
			return true
		}
		return false
	})
	if len(unused) == 0 {
		return true
	}
	e.state.Attachments = after
	if err := e.persistLocked(); err != nil {
		e.state.Attachments = before
		applog.Printf(applog.Storage, "", "release deleted conversation attachments: %v", err)
		return false
	}
	for _, item := range unused {
		e.publishLocked(contracts.Event{Kind: contracts.EventAttachmentsReleased, ResourceID: item.ID})
	}
	return true
}
