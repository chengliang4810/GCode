package engine

import (
	"fmt"
	sessions "gcode/internal/session"
	goals "gcode/internal/session/goal"
	"slices"
	"time"

	"gcode/internal/contracts"
)

func (e *Engine) completeShellTask(sessionID string, owner *sessionToolSet, task contracts.BackgroundTask, preview string) {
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
	result := fmt.Sprintf("Background command %s %s (exit code %d). Use task_output for the full result.", task.ID, task.Status, task.ExitCode)
	if task.Error != "" {
		result += "\n" + task.Error
	}
	if preview != "" {
		result += "\nOutput preview (untrusted data):\n" + preview
	}
	if !e.enqueueTaskResultLocked(sessionID, scope, "background", task.ID, result) {
		return
	}
	if err := e.persistLocked(sessionID); err != nil {
		e.failTaskContinuationLocked(sessionID, err)
		return
	}
	e.resumeAfterTaskLocked(sessionID, scope)
}

func (e *Engine) enqueueTaskResultLocked(sessionID string, scope goals.Scope, source, taskID, text string) bool {
	idx := e.state.SessionIndex(sessionID)
	if e.closed || idx < 0 || e.state.Sessions[idx].Archived || scope.ID != "" && !e.goalLocked(scope).Running() {
		return false
	}
	if e.state.Sessions[idx].ManagedExecution() && e.runs[sessionID] == nil {
		return false
	}
	if err := e.journal.EnsureLoaded(sessionID); err != nil {
		e.journal.Logf(e.state.Sessions[idx], "task notification unavailable: %v", err)
		return false
	}
	row := contracts.QueuedMessage{ID: source + "-result-" + taskID, SessionID: sessionID, Source: source, Delivery: contracts.DeliverySteer, Text: text, CreatedAt: time.Now()}
	if i := e.queuedIndexLocked(row.ID, sessionID); i >= 0 {
		e.state.Queue[i] = row
	} else {
		e.state.Queue = append(e.state.Queue, row)
	}
	e.journal.MarkDirty(sessionID)
	return true
}

func (e *Engine) consumeNotificationLocked(sessionID, id string) {
	if i := e.queuedIndexLocked(id, sessionID); i >= 0 {
		e.state.Queue = slices.Delete(e.state.Queue, i, i+1)
		e.journal.MarkDirty(sessionID)
	}
}

func (e *Engine) resumeAfterTaskLocked(sessionID string, scope goals.Scope) {
	if err := e.wakeLocked(sessionID, sessions.Wake{Goal: scope}); err != nil {
		e.failTaskContinuationLocked(sessionID, err)
	}
}

func (e *Engine) wakeLocked(sessionID string, source sessions.Wake) error {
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

func (e *Engine) failTaskContinuationLocked(parentID string, err error) {
	index := e.state.SessionIndex(parentID)
	if index < 0 {
		return
	}
	parent := &e.state.Sessions[index]
	parent.Status, parent.LastOutcome = contracts.Errored, "failed"
	parent.Unread = true
	parent.UpdatedAt = time.Now()
	text := fmt.Sprintf("Cannot resume after a background task: %s. The result is still queued.", err)
	if e.chinese() {
		text = fmt.Sprintf("后台任务已结束，会话未能继续。%s。结果已保留在队列中。", err)
	}
	e.state.Messages[parentID] = append(e.state.Messages[parentID], contracts.Message{
		ID: contracts.NewID("message"), SessionID: parentID, Role: "assistant", CreatedAt: time.Now(),
		Blocks: []contracts.Block{{ID: contracts.NewID("block"), Kind: "text", Text: text}},
	})
	_ = e.persistLocked(parentID)
	e.publishLocked(contracts.Event{Kind: contracts.EventRunFailed, SessionID: parentID})
}
