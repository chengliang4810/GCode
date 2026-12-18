package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"gcode/internal/applog"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

type sessionCleanupRecord struct {
	RootID      string   `json:"rootId"`
	Workspace   string   `json:"workspace,omitempty"`
	Record      string   `json:"record"`
	Attachments []string `json:"attachments,omitempty"`
	Outputs     []string `json:"outputs,omitempty"`
	Images      []string `json:"images,omitempty"`
}

type sessionCleanup struct {
	id string
	sessionCleanupRecord
	owner *sessionToolSet
}

func (e *Engine) newSessionCleanupLocked(session contracts.Session) sessionCleanup {
	job := sessionCleanup{id: session.ID, sessionCleanupRecord: sessionCleanupRecord{
		RootID: session.StorageRootID, Workspace: session.CWD, Record: e.sessionRecords[session.ID],
		Images: e.sessionImages[session.ID].Hashes,
	}}
	if _, dirty := e.sessionDirty[session.ID]; dirty && e.loadedSessions[session.ID] {
		live := e.liveCleanupRecordLocked(session.ID)
		job.Outputs = toolOutputFiles(live)
		job.Attachments = attachmentIDsInRecord(live, attachmentIDs(e.state.Attachments))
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
	for id, job := range e.pendingSessionCleanup {
		e.enqueueSessionCleanupLocked(sessionCleanup{id: id, sessionCleanupRecord: job})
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
			delete(e.pendingSessionCleanup, job.id)
			e.mu.Unlock()
		}
	}
}

func (e *Engine) cleanDeletedSession(job sessionCleanup) bool {
	if job.owner != nil {
		job.owner.cleanup()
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
	outputs := append(slices.Clone(job.Outputs), e.ownedSessionToolOutputs(session)...)
	attachments := slices.Clone(job.Attachments)
	e.mu.Lock()
	candidates := attachmentIDs(e.state.Attachments)
	e.mu.Unlock()
	if disk, err := e.readSessionDisk(session, job.Record); err == nil {
		outputs = append(outputs, toolOutputFiles(disk)...)
		attachments = append(attachments, attachmentIDsInRecord(disk, candidates)...)
	} else if !errors.Is(err, os.ErrNotExist) {
		return false
	}
	outputs = slices.Compact(slices.Sorted(slices.Values(outputs)))
	attachments = slices.Compact(slices.Sorted(slices.Values(attachments)))
	if (len(outputs) != 0 || len(attachments) != 0) && !e.cleanUnreferencedSessionAssets(outputs, attachments) {
		return false
	}
	if !e.cleanDeletedSessionImages(job.RootID, job.Images) {
		return false
	}
	if err := e.removeHookTranscript(session); err != nil && !errors.Is(err, os.ErrNotExist) {
		applog.Printf(applog.Storage, "", "remove hook transcript %q: %v", job.id, err)
		return false
	}
	if err := e.removeSessionRecord(job.RootID, job.id, job.Record); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false
	}
	e.releaseEmptySessionDirectories(session)
	return logErr == nil
}

func (e *Engine) cleanDeletedSessionImages(rootID string, hashes []string) bool {
	if len(hashes) == 0 {
		return true
	}
	store := sessionImageStore{storage: e.storage, rootID: rootID}
	if err := store.open(false); err != nil {
		return errors.Is(err, errImageDirectoryMissing)
	}
	defer store.close()
	for _, hash := range hashes {
		// Hash the file without blocking commits. Recheck committed references
		// under the transaction gate immediately before unlinking it.
		err := store.copyVerified(imageBlob{hash, -1}, io.Discard)
		if err == nil {
			e.mu.Lock()
			referenced := false
			for _, refs := range e.sessionImages {
				if refs.RootID == rootID && slices.Contains(refs.Hashes, hash) {
					referenced = true
					break
				}
			}
			if !referenced {
				err = storage.RemoveRoot(store.folder, hash)
			}
			e.mu.Unlock()
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, errImageTypeOrSize) && !errors.Is(err, errImageChecksum) {
			return false
		}
	}
	return true
}

type cleanupReferences struct {
	outputs     []string
	attachments []string
}

// Read immutable records outside the transaction gate. If a concurrent save
// changes one, reuse the other results and read the new version. Only an
// unchanged index and a check of live changes can authorize deletion.
func (e *Engine) cleanUnreferencedSessionAssets(outputs, attachments []string) bool {
	type checkedRecord struct {
		record string
		refs   cleanupReferences
		err    error
	}
	checked := make(map[string]checkedRecord)
	for range 3 {
		e.mu.Lock()
		records := maps.Clone(e.sessionRecords)
		sessions := slices.Clone(e.state.Sessions)
		indexed := maps.Clone(e.toolOutputRefs)
		e.mu.Unlock()
		for _, session := range sessions {
			id, record := session.ID, records[session.ID]
			if len(attachments) == 0 {
				if _, ok := indexed[id]; ok {
					continue
				}
			}
			if prev, ok := checked[id]; ok && prev.record == record {
				continue
			}
			disk, err := e.readSessionDisk(session, record)
			var refs cleanupReferences
			if err == nil {
				refs.outputs = toolOutputFiles(disk)
				refs.attachments = attachmentIDsInRecord(disk, attachments)
			}
			checked[id] = checkedRecord{record: record, refs: refs, err: err}
		}
		e.mu.Lock()
		if !maps.Equal(records, e.sessionRecords) {
			e.mu.Unlock()
			continue
		}
		keepOutputs, keepAttachments := make(map[string]bool), make(map[string]bool)
		for _, session := range e.state.Sessions {
			id := session.ID
			if scanned, ok := checked[id]; ok && scanned.record == records[id] {
				if scanned.err != nil {
					e.mu.Unlock()
					return false
				}
				if e.toolOutputRefs == nil {
					e.toolOutputRefs = make(map[string][]string)
				}
				e.toolOutputRefs[id] = scanned.refs.outputs
				keepCleanupReferences(scanned.refs, keepOutputs, keepAttachments)
			} else {
				keepCleanupReferences(cleanupReferences{outputs: indexed[id]}, keepOutputs, keepAttachments)
			}
			if _, dirty := e.sessionDirty[id]; dirty && e.loadedSessions[id] {
				live := e.liveCleanupRecordLocked(id)
				keepCleanupReferences(cleanupReferences{
					outputs: toolOutputFiles(live), attachments: attachmentIDsInRecord(live, attachments),
				}, keepOutputs, keepAttachments)
			}
		}
		if !e.collectDeletedAttachmentsLocked(attachments, keepAttachments) {
			e.mu.Unlock()
			return false
		}
		e.mu.Unlock()
		// Only the owner creates paths inside its tool-results directory.
		// Once no live or committed history references a path belonging to a
		// deleted owner, future branches have no reference they can inherit.
		for _, path := range outputs {
			if !keepOutputs[path] {
				e.removeUnreferencedToolOutput(path, records)
			}
		}
		return true
	}
	return false
}

func keepCleanupReferences(refs cleanupReferences, outputs, attachments map[string]bool) {
	for _, path := range refs.outputs {
		outputs[filepath.Clean(path)] = true
	}
	for _, id := range refs.attachments {
		attachments[id] = true
	}
}

func (e *Engine) collectDeletedAttachmentsLocked(candidates []string, keep map[string]bool) bool {
	if len(candidates) == 0 {
		return true
	}
	before := e.state.Attachments
	var unused []contracts.Attachment
	for _, item := range before {
		if !keep[item.ID] && slices.Contains(candidates, item.ID) {
			unused = append(unused, item)
		}
	}
	if len(unused) == 0 {
		return true
	}
	e.state.Attachments = slices.DeleteFunc(slices.Clone(before), func(item contracts.Attachment) bool {
		return !keep[item.ID] && slices.Contains(candidates, item.ID)
	})
	if err := e.persistLocked(); err != nil {
		e.state.Attachments = before
		applog.Printf(applog.Storage, "", "release deleted conversation attachments: %v", err)
		return false
	}
	for _, item := range unused {
		e.removeAttachmentFile(item)
		e.publishLocked(contracts.Event{Kind: "attachments.released", ResourceID: item.ID})
	}
	return true
}

func attachmentIDs(items []contracts.Attachment) []string {
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return ids
}

func attachmentIDsInRecord(record any, candidates []string) []string {
	if len(candidates) == 0 {
		return nil
	}
	data, err := json.Marshal(record)
	if err != nil {
		// Preserve all candidates if a resource reference cannot be checked.
		return slices.Clone(candidates)
	}
	var referenced []string
	for _, id := range candidates {
		if bytes.Contains(data, []byte(id)) {
			referenced = append(referenced, id)
		}
	}
	return referenced
}
