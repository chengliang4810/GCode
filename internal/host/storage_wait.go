package host

import (
	"context"
	"errors"
	"time"

	"gcode/internal/contracts"
	sessions "gcode/internal/session"
	"gcode/internal/storage"
)

func retryableStorageError(err error) bool {
	return storage.IsDiskFull(err) && !errors.Is(err, storage.ErrReplacementNotSynced)
}

type storageWait struct {
	writers int
	pending bool
}

func (e *Host) pendingSaveLocked(id string, pending bool) {
	state := e.storageWaits[id]
	state.pending = pending
	e.updateStorageWaitLocked(id, state)
}

func (e *Host) updateStorageWaitLocked(id string, state storageWait) {
	i := e.state.SessionIndex(id)
	waiting := state.pending || state.writers > 0
	if !waiting || i < 0 {
		delete(e.storageWaits, id)
	} else {
		if e.storageWaits == nil {
			e.storageWaits = make(map[string]storageWait)
		}
		e.storageWaits[id] = state
	}
	if i < 0 || e.state.Sessions[i].WaitingForStorage == waiting {
		return
	}
	e.state.Sessions[i].WaitingForStorage = waiting
	if waiting {
		e.storage.ReclaimLogSpace(e.state.Sessions[i].StorageRootID)
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventSessionUpdated, SessionID: id})
}

func (e *Host) saveRunLocked(id string, run *sessions.Execution) error {
	return e.retryRunSaveLocked(id, run, func() error { return e.persistLocked(id) })
}

func (e *Host) retryRunSaveLocked(id string, run *sessions.Execution, write func() error) error {
	err := write()
	if !retryableStorageError(err) || run == nil || e.runs[id] != run {
		return err
	}
	return e.waitForStorageLocked(id, run.Stopping(), err, write)
}

// Only the storage write can be retried. Release both locks while waiting and
// rebuild the commit from live state, as other sessions may have committed.
func (e *Host) waitForStorageLocked(id string, stop <-chan struct{}, err error, write func() error) error {
	if e.closed || e.state.SessionIndex(id) < 0 {
		return context.Canceled
	}
	state := e.storageWaits[id]
	state.writers++
	e.updateStorageWaitLocked(id, state)
	defer func() {
		state := e.storageWaits[id]
		state.writers--
		e.updateStorageWaitLocked(id, state)
	}()
	delay := time.Second
	for retryableStorageError(err) {
		e.mu.Unlock()
		select {
		case <-stop:
		case <-e.background.Done():
		case <-time.After(delay):
		}
		e.mu.Lock()
		if e.closed || e.state.SessionIndex(id) < 0 {
			return context.Canceled
		}
		select {
		case <-stop:
			return context.Canceled
		default:
		}
		err = write()
		delay = min(delay*2, messagePersistInterval)
	}
	return err
}

// Only the headers change while the completed turn is waiting. The reply,
// tool results, accounting and goal changes were applied exactly once.
func (e *Host) saveFinishedRunLocked(id string, run *sessions.Execution) error {
	err := e.persistLocked(id)
	if !retryableStorageError(err) {
		e.pendingSaveLocked(id, false)
		return err
	}
	select {
	case <-run.Stopping():
		e.pendingSaveLocked(id, true)
		return err
	default:
	}
	index := e.state.SessionIndex(id)
	if index < 0 || e.closed {
		return err
	}
	final := e.state.Sessions[index]
	var record contracts.Run
	for i := len(e.state.Runs) - 1; i >= 0; i-- {
		if e.state.Runs[i].ID == run.ID {
			record = e.state.Runs[i]
			break
		}
	}
	if record.ID == "" {
		return err
	}
	active := contracts.Run{ID: run.ID, SessionID: id, RequestID: record.RequestID, StartedAt: record.StartedAt, Status: contracts.RunStatusRunning, Compacting: run.Compacting}
	setHeaders := func(row contracts.Run, status contracts.SessionStatus, outcome string) {
		if i := e.state.SessionIndex(id); i >= 0 {
			e.state.Sessions[i].Status, e.state.Sessions[i].LastOutcome = status, outcome
		}
		for i := len(e.state.Runs) - 1; i >= 0; i-- {
			if e.state.Runs[i].ID == run.ID {
				e.state.Runs[i] = row
				break
			}
		}
	}
	waiting := func() {
		e.runs[id] = run
		setHeaders(active, contracts.Working, "")
	}
	waiting()
	retryErr := e.waitForStorageLocked(id, run.Stopping(), err, func() error {
		delete(e.runs, id)
		setHeaders(record, final.Status, final.LastOutcome)
		err := e.persistLocked(id)
		if retryableStorageError(err) {
			waiting()
		}
		return err
	})
	if errors.Is(retryErr, context.Canceled) {
		delete(e.runs, id)
		record.Status, record.FinishReason, record.Error = contracts.RunStatusInterrupted, contracts.FinishReasonUserStop, context.Canceled.Error()
		setHeaders(record, contracts.Idle, contracts.RunStatusInterrupted)
		e.pendingSaveLocked(id, true)
		return errors.Join(retryErr, err)
	}
	return retryErr
}
