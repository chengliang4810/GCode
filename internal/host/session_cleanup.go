package host

import (
	"errors"
	"gcode/internal/applog"
	sessionstore "gcode/internal/session/store"
	"gcode/internal/terminalhost"
	"os"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

type sessionCleanup struct {
	id string
	sessionstore.Cleanup
	owner     *sessionToolSet
	terminals []*terminalhost.Session
}

func (e *Host) enqueueSessionCleanupLocked(job sessionCleanup) {
	e.releaseBrowserLocked(job.id)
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
func (e *Host) retryPendingSessionCleanupLocked() {
	if e.closed || e.cleanupDone != nil {
		return
	}
	for id, job := range e.journal.PendingCleanup {
		e.enqueueSessionCleanupLocked(sessionCleanup{id: id, Cleanup: job})
	}
}

func (e *Host) drainSessionCleanup(done chan struct{}) {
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

func (e *Host) cleanDeletedSession(job sessionCleanup) bool {
	for _, process := range job.terminals {
		_ = process.Close()
	}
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
	session := contracts.Session{ID: job.id, StorageRootID: job.RootID, CWD: job.Workspace}
	outputs, err := e.journal.CleanupOutputs(session, job.Cleanup)
	if err != nil {
		return false
	}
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
	if err := e.journal.RemoveHistory(session, job.Record); err != nil {
		return false
	}
	return logErr == nil
}

func (e *Host) cleanUnreferencedSessionAssets(outputs []string, attachments map[string]string) bool {
	e.mu.Lock()
	unused := e.journal.Unreferenced(outputs, attachments)
	ok := e.collectDeletedAttachmentsLocked(unused.Attachments)
	e.mu.Unlock()
	if !ok {
		return false
	}
	for id, root := range unused.Attachments {
		if err := e.uploads().Remove(root, id); err != nil {
			return false
		}
	}
	return e.journal.RemoveOutputs(unused) == nil
}

func (e *Host) collectDeletedAttachmentsLocked(candidates map[string]string) bool {
	if len(candidates) == 0 {
		return true
	}
	before := e.state.Attachments
	var unused []contracts.Attachment
	after := slices.DeleteFunc(slices.Clone(before), func(item contracts.Attachment) bool {
		if root, found := candidates[item.ID]; found && root == item.StorageRootID {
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
