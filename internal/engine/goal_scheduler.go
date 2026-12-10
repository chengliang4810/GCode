package engine

import (
	"fmt"
	"slices"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

// A conversation's goal and its wake-up entry share one index commit. The
// scheduler does not need to load conversation bodies to discover due work.
type goalScheduleEntry struct {
	ID     string              `json:"id"`
	Phase  contracts.GoalPhase `json:"phase"`
	WakeAt time.Time           `json:"wakeAt,omitzero"`
}

func scheduleForGoal(goal *contracts.SessionGoal) goalScheduleEntry {
	entry := goalScheduleEntry{ID: goal.ID, Phase: goal.Phase}
	if goal.Wait != nil && goal.Wait.RetryAt != nil {
		entry.WakeAt = *goal.Wait.RetryAt
	}
	return entry
}

func (entry goalScheduleEntry) due(now time.Time) bool {
	return entry.Phase != contracts.GoalWaiting || !entry.WakeAt.IsZero() && !entry.WakeAt.After(now)
}

func goalResumePhase(goal *contracts.SessionGoal) contracts.GoalPhase {
	if goal.Phase == contracts.GoalVerifying || goal.Wait != nil && goal.Wait.ResumePhase == contracts.GoalVerifying {
		return contracts.GoalVerifying
	}
	return contracts.GoalWorking
}

func waitGoal(goal *contracts.SessionGoal, now time.Time, kind contracts.GoalWaitKind, retryAt *time.Time, reason string) {
	resume := goalResumePhase(goal)
	goal.Phase = contracts.GoalWaiting
	goal.Reason = reason
	goal.Wait = &contracts.GoalWait{Kind: kind, RetryAt: retryAt, ResumePhase: resume}
	settleGoalTime(goal, now)
}

func goalRetryTime(now time.Time, attempts int, retryAfter *time.Duration) time.Time {
	delays := [...]time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute}
	delay := delays[min(max(attempts-1, 0), len(delays)-1)]
	if retryAfter != nil {
		delay = max(delay, *retryAfter)
	}
	return now.Add(delay)
}

func (e *Engine) settleGoalRunLocked(sessionID string, goal *contracts.SessionGoal, runErr error, now time.Time) {
	if !goal.Running() {
		return
	}
	switch {
	case e.closed:
		waitGoal(goal, now, contracts.GoalWaitRetry, &now, "The host stopped. The goal will continue when the host starts.")
	case model.IsContextOverflow(runErr):
		waitGoal(goal, now, contracts.GoalWaitContext, nil, "Required context does not fit the selected model.")
	default:
		failure := model.ClassifyFailure(runErr)
		switch failure.Reason {
		case model.RetryWaitingForNetwork, "network", "timeout", "rate_limited", "server", "stream_interrupted":
			goal.RetryAttempts = min(goal.RetryAttempts+1, 3)
			next := goalRetryTime(now, goal.RetryAttempts, failure.RetryAfter)
			waitGoal(goal, now, contracts.GoalWaitRetry, &next, goalFailureReason(failure, runErr))
		case "authentication", "quota", "tls":
			var next *time.Time
			if failure.Reason == "quota" && failure.RetryAfter != nil {
				at := goalRetryTime(now, 1, failure.RetryAfter)
				next = &at
			}
			waitGoal(goal, now, contracts.GoalWaitModel, next, goalFailureReason(failure, runErr))
		default:
			reason := "Execution ended before completion was verified. Waiting for new information."
			if runErr != nil {
				reason = goalExcerpt(runErr.Error(), 400)
			}
			waitGoal(goal, now, contracts.GoalWaitProgress, nil, reason)
		}
	}
	e.logGoalScheduleLocked(sessionID, goal, "waiting")
}

func goalFailureReason(failure model.Failure, err error) string {
	if failure.HTTPStatus > 0 {
		return fmt.Sprintf("Model request failed (HTTP %d): %s.", failure.HTTPStatus, failure.Reason)
	}
	return goalExcerpt(err.Error(), 400)
}

func (e *Engine) runGoalScheduler() {
	defer e.wg.Done()
	e.runGoalSchedulerCycle(time.Now())
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-e.done:
			return
		case now := <-ticker.C:
			e.runGoalSchedulerCycle(now)
		}
	}
}

func (e *Engine) runGoalSchedulerCycle(now time.Time) {
	e.mu.Lock()
	var due []string
	if !e.closed {
		for sessionID, entry := range e.goalSchedules {
			index := e.sessionIndex(sessionID)
			if index < 0 || e.state.Sessions[index].Archived || e.goalResumeBusyLocked(sessionID) {
				continue
			}
			if entry.due(now) && !e.goalAdmissionRetry[sessionID].After(now) {
				due = append(due, sessionID)
			}
		}
	}
	e.mu.Unlock()
	slices.Sort(due)

	for _, sessionID := range due {
		if err := e.prepareViewedSession(e.background, sessionID); err != nil {
			return
		}
		e.mu.Lock()
		e.wakeDueGoalLocked(sessionID, now)
		e.mu.Unlock()
	}
}

func (e *Engine) wakeDueGoalLocked(sessionID string, now time.Time) {
	index := e.sessionIndex(sessionID)
	if e.closed || index < 0 || e.goalResumeBusyLocked(sessionID) {
		return
	}
	session := e.state.Sessions[index]
	entry, exists := e.goalSchedules[sessionID]
	if session.Archived || !exists || !entry.due(now) {
		return
	}
	if !e.loadedSessions[sessionID] {
		e.goalAdmissionRetry[sessionID] = now.Add(time.Minute)
		return
	}
	if !e.goalAdmissionRetry[sessionID].IsZero() && e.goalAdmissionRetry[sessionID].After(now) {
		return
	}
	goal := session.Goal
	if goal == nil || goal.ID != entry.ID || goal.Status != contracts.GoalActive || !scheduleForGoal(goal).due(now) {
		return
	}
	if err := e.startPendingGoalLocked(session); err != nil {
		e.deferGoalAdmissionLocked(sessionID, err, now)
	} else {
		delete(e.goalAdmissionRetry, sessionID)
		e.logGoalScheduleLocked(sessionID, goal, "woken")
	}
}

func (e *Engine) deferGoalAdmissionLocked(sessionID string, cause error, now time.Time) {
	index := e.sessionIndex(sessionID)
	if index < 0 {
		return
	}
	session := &e.state.Sessions[index]
	if session.Goal == nil || session.Goal.Status != contracts.GoalActive {
		return
	}
	next := now.Add(time.Minute)
	e.goalAdmissionRetry[sessionID] = next
	kind := contracts.GoalWaitRetry
	if session.StorageError != "" {
		kind = contracts.GoalWaitStorage
	}
	waitGoal(session.Goal, now, kind, &next, goalExcerpt(cause.Error(), 400))
	e.logGoalScheduleLocked(sessionID, session.Goal, "admission_deferred")
	if err := e.persistLocked(sessionID); err != nil {
		e.publishLocked(contracts.Event{Kind: "goal.changed", SessionID: sessionID, Error: err.Error()})
		return
	}
	e.publishLocked(contracts.Event{Kind: "goal.changed", SessionID: sessionID})
}

func (e *Engine) logGoalScheduleLocked(sessionID string, goal *contracts.SessionGoal, action string) {
	if index := e.sessionIndex(sessionID); index >= 0 {
		entry := scheduleForGoal(goal)
		kind := contracts.GoalWaitKind("")
		if goal.Wait != nil {
			kind = goal.Wait.Kind
		}
		e.sessionLogf(e.state.Sessions[index], "goal.%s goal=%q revision=%d phase=%q kind=%q retry_at=%v",
			action, goal.ID, goal.Revision, goal.Phase, kind, entry.WakeAt)
	}
}
