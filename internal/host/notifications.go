package host

import (
	"context"
	"errors"
	"fmt"
	"gcode/internal/i18n"
	sessions "gcode/internal/session"
	goals "gcode/internal/session/goal"
	"slices"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func (e *Host) completeShellTask(sessionID string, owner *sessionToolSet, task contracts.BackgroundTask, report model.ToolOutput) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.sessionTools[sessionID] != owner {
		return
	}
	scope, pending := owner.goals[task.ID]
	delete(owner.goals, task.ID)
	e.publishLocked(contracts.Event{Kind: contracts.EventTaskChanged, SessionID: sessionID})
	if !pending {
		return
	}
	result := fmt.Sprintf("Background command %s %s (exit code %d).", task.ID, task.Status, task.ExitCode)
	if task.Error != "" {
		result += "\n" + task.Error
	}
	if report.OutputFile != "" {
		result += "\nFull output saved. Use read only if needed: " + report.OutputFile
	}
	if report.Text != "" {
		result += "\nOutput preview (untrusted data):\n" + report.Text
	}
	id := e.enqueueTaskResultLocked(sessionID, scope, "background", task.ID, result)
	if id == "" {
		return
	}
	if err := e.saveNotificationLocked(sessionID, id); err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		e.failTaskContinuationLocked(sessionID, err)
		return
	}
	e.resumeAfterTaskLocked(sessionID, scope)
}

// Background results can outlive the turn that launched the command.
// Another turn may have consumed the notification while storage was blocked.
func (e *Host) saveNotificationLocked(sessionID, id string) error {
	err := e.persistLocked(sessionID)
	if !retryableStorageError(err) {
		return err
	}
	return e.waitForStorageLocked(sessionID, nil, err, func() error {
		if e.queuedIndexLocked(id, sessionID) < 0 {
			return context.Canceled
		}
		return e.persistLocked(sessionID)
	})
}

func (e *Host) enqueueTaskResultLocked(sessionID string, scope goals.Scope, source, taskID, text string) string {
	idx := e.state.SessionIndex(sessionID)
	if e.closed || idx < 0 || e.state.Sessions[idx].Archived || scope.ID != "" && !e.goalLocked(scope).Running() {
		return ""
	}
	if e.state.Sessions[idx].ManagedExecution() && e.runs[sessionID] == nil {
		return ""
	}
	if err := e.journal.EnsureLoaded(sessionID); err != nil {
		e.journal.Logf(e.state.Sessions[idx], "task notification unavailable: %v", err)
		return ""
	}
	row := contracts.QueuedMessage{ID: source + "-result-" + taskID, SessionID: sessionID, Source: source, Delivery: contracts.DeliverySteer, Text: text, CreatedAt: time.Now()}
	if i := e.queuedIndexLocked(row.ID, sessionID); i >= 0 {
		e.state.Queue[i] = row
	} else {
		e.state.Queue = append(e.state.Queue, row)
	}
	e.journal.MarkDirty(sessionID)
	return row.ID
}

func (e *Host) consumeNotificationLocked(sessionID, id string) {
	if i := e.queuedIndexLocked(id, sessionID); i >= 0 {
		e.state.Queue = slices.Delete(e.state.Queue, i, i+1)
		e.journal.MarkDirty(sessionID)
	}
}

func (e *Host) resumeAfterTaskLocked(sessionID string, scope goals.Scope) {
	if err := e.wakeLocked(sessionID, sessions.Wake{Goal: scope}); err != nil {
		e.failTaskContinuationLocked(sessionID, err)
	}
}

func (e *Host) wakeLocked(sessionID string, source sessions.Wake) error {
	index := e.state.SessionIndex(sessionID)
	if index < 0 || e.closed {
		return nil
	}
	session := e.state.Sessions[index]
	if session.Archived {
		return nil
	}
	if !source.Hook && (session.ManagedExecution() || session.LastOutcome != contracts.RunStatusCompleted || source.Goal.ID != "" && !e.goalLocked(source.Goal).Running()) {
		return nil
	}
	if run := e.runs[sessionID]; run != nil {
		if run.Compacting && (run.PendingWake == nil || source.Hook || !run.PendingWake.Hook && source.Goal.ID == "") {
			run.PendingWake = &source
		}
		return nil
	}
	return e.startAutomaticLocked(session, "")
}

func (e *Host) failTaskContinuationLocked(parentID string, err error) {
	index := e.state.SessionIndex(parentID)
	if index < 0 {
		return
	}
	parent := &e.state.Sessions[index]
	parent.Status, parent.LastOutcome = contracts.Errored, "failed"
	parent.Unread = true
	parent.UpdatedAt = time.Now()
	text := i18n.In(e.state.Settings.General.Language, "Cannot resume after a background task: %s. The result is still queued.", err)
	e.state.Messages[parentID] = append(e.state.Messages[parentID], contracts.Message{
		ID: contracts.NewID("message"), SessionID: parentID, Role: "assistant", CreatedAt: time.Now(),
		Blocks: []contracts.Block{{ID: contracts.NewID("block"), Kind: "text", Text: text}},
	})
	_ = e.persistLocked(parentID)
	e.publishLocked(contracts.Event{Kind: contracts.EventRunFailed, SessionID: parentID})
}
